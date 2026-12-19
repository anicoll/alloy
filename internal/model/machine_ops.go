package model

import (
	"fmt"
	"sort"
	"strings"
)

// viol records a violation with the trace of the schedule that found
// it, so every report is a replayable execution trace.
func (m *machine) record(code, msg, obj string) {
	hint := ""
	switch code {
	case "use_after_free":
		hint = "object is released after the last access that would need it"
	case "double_release":
		hint = "object is released again at another branch of the schedule"
	case "release_with_borrows":
		hint = "object is released while a borrow is still outstanding"
	case "release_with_aliases":
		hint = "release is not exclusive: other aliases still name the object"
	case "signal_without_obligation":
		hint = "completion signal has no outstanding obligation"
	case "outstanding_obligation":
		hint = "an object or completion obligation was never discharged"
	}
	m.viol = append(m.viol, Violation{
		Code:  code,
		Msg:   msg + " (" + obj + ")",
		Obj:   obj,
		Hint:  hint,
		Trace: append([]string{}, m.trace...),
	})
}

// resolve finds the identity bound to a name in the current frame.
func (m *machine) resolve(g *goroutine, name string) *ident {
	f := g.cur()
	if f == nil {
		return nil
	}
	return f.Env[name]
}

// bind binds a name to an identity in the current frame.
func (m *machine) bind(g *goroutine, name string, id *ident) {
	f := g.cur()
	if f == nil {
		return
	}
	f.Env[name] = id
}

// unbind removes a name from the current frame.
func (m *machine) unbind(g *goroutine, name string) {
	f := g.cur()
	if f == nil {
		return
	}
	delete(f.Env, name)
}

func (m *machine) doAlloc(g *goroutine, in Instr) {
	obj := &Object{
		ID:         m.world.nextID,
		Generation: m.world.nextGen(),
		State:      StateLive,
		Owner:      g.ID,
		Aliases:    1,
		Borrows:   0,
	}
	m.world.nextID++
	m.world.objs[obj.ID] = obj
	m.bind(g, in.Name, &ident{kind: "object", obj: obj})
	m.traceAlloc(g, in, obj)
}

func (m *machine) traceAlloc(g *goroutine, in Instr, obj *Object) {
	m.trace = append(m.trace, fmt.Sprintf("G%d: %s := %s(%s) #%d generation %d",
		g.ID, in.Name, in.Callee, strings.Join(in.Args, ", "), obj.ID, obj.Generation))
}

func (m *machine) doAlias(g *goroutine, in Instr) {
	src := m.resolve(g, in.Ptr)
	if src == nil || src.kind != "object" {
		m.record("alias_of_non_object", "alias target is not a named object", in.Ptr)
		return
	}
	// the source identity keeps its name; the target gains a second alias
	dst := m.resolve(g, in.Name)
	if dst != nil && dst.kind == "object" {
		dst.obj.Aliases--
		m.retireAlias(dst.obj)
	}
	src.obj.Aliases++
	m.bind(g, in.Name, &ident{kind: "object", obj: src.obj})
}

func (m *machine) doMove(g *goroutine, in Instr) {
	src := m.resolve(g, in.Ptr)
	if src == nil || src.kind != "object" {
		m.record("move_of_non_object", "move target is not a named object", in.Ptr)
		return
	}
	dst := m.resolve(g, in.Name)
	if dst != nil && dst.kind == "object" {
		dst.obj.Aliases--
		m.retireAlias(dst.obj)
	}
	// the source name is dropped: ownership moved to the target
	src.obj.Aliases--
	m.bind(g, in.Name, &ident{kind: "object", obj: src.obj})
	m.unbind(g, in.Ptr)
}

func (m *machine) doBorrow(g *goroutine, in Instr) {
	src := m.resolve(g, in.Ptr)
	if src == nil || src.kind != "object" {
		m.record("borrow_of_non_object", "borrow target is not a named object", in.Ptr)
		return
	}
	src.obj.Borrows++
	m.bind(g, in.Name, &ident{kind: "object", obj: src.obj})
}

func (m *machine) doAccess(g *goroutine, in Instr, kind string) {
	id := m.resolve(g, in.Ptr)
	if id == nil {
		m.record("access_undefined", fmt.Sprintf("%s of undefined variable %s", kind, in.Ptr), in.Ptr)
		return
	}
	if id.kind != "object" {
		m.record("access_non_object", fmt.Sprintf("%s of non-object %s", kind, in.Ptr), in.Ptr)
		return
	}
	if id.obj.State != StateLive {
		m.record("use_after_free", fmt.Sprintf("access to freed object %s", id.obj.NameRef()), id.obj.NameRef())
		return
	}
	// a live access is fine: the object is still reachable through this name
}

func (m *machine) doSpawn(g *goroutine, in Instr) {
	callee, ok := m.world.fun(in.Callee)
	if !ok {
		m.record("spawn_unknown", fmt.Sprintf("unknown callee %s", in.Callee), in.Callee)
		return
	}
	// bind the callee's parameters to the caller's argument identities
	child := &goroutine{ID: m.world.nextID}
	m.world.nextID++
	if child.ID >= m.opts.MaxGoroutines {
		m.trunc = true
		return
	}
	m.world.gs[child.ID] = child
	child.push(callee)
	for i, p := range callee.Params {
		if i < len(in.Args) {
			if a := m.resolve(g, in.Args[i]); a != nil {
				child.cur().Env[p] = a
				if a.kind == "object" {
					a.obj.Aliases++
					a.obj.Borrows++
				}
			}
		}
	}
	m.traceSpawn(g, in, child)
}

func (m *machine) traceSpawn(g *goroutine, in Instr, child *goroutine) {
	m.trace = append(m.trace, fmt.Sprintf("G%d: go %s(%s) -> G%d",
		g.ID, in.Callee, strings.Join(in.Args, ", "), child.ID))
}

func (m *machine) doSend(g *goroutine, in Instr) {
	c, ok := m.world.chanDecl(in.Chan)
	if !ok {
		m.record("send_unknown_channel", fmt.Sprintf("unknown channel %s", in.Chan), in.Chan)
		return
	}
	if len(c.Buf) >= c.Cap {
		// blocked: the scheduler will not admit this step (see blocked)
		return
	}
	v := m.resolve(g, in.Ptr)
	if v == nil || v.kind != "object" {
		m.record("send_non_object", fmt.Sprintf("channel %s receives a non-object", in.Chan), in.Chan)
		return
	}
	// the value leaves this goroutine: the channel holds the reference
	c.Buf = append(c.Buf, v.obj)
	v.obj.Aliases++
	m.traceSend(g, in, v.obj)
}

func (m *machine) doReceive(g *goroutine, in Instr) {
	c, ok := m.world.chanDecl(in.Chan)
	if !ok {
		m.record("receive_unknown_channel", fmt.Sprintf("unknown channel %s", in.Chan), in.Chan)
		return
	}
	if len(c.Buf) == 0 {
		// blocked: the scheduler will not admit this step (see blocked)
		return
	}
	v := c.Buf[0]
	c.Buf = c.Buf[1:]
	v.Aliases--
	v.Borrows--
	m.bind(g, in.Name, &ident{kind: "object", obj: v})
	m.traceReceive(g, in, v)
}

func (m *machine) doSignal(g *goroutine, in Instr) {
	gd, ok := m.world.groupDecl(in.Ptr)
	if !ok {
		m.record("signal_unknown_group", fmt.Sprintf("unknown WaitGroup %s", in.Ptr), in.Ptr)
		return
	}
	if gd.Counter <= 0 {
		m.record("signal_without_obligation", fmt.Sprintf("signal on unowned WaitGroup %s", in.Ptr), in.Ptr)
		return
	}
	gd.Counter--
	m.traceSignal(g, in)
}

func (m *machine) doRelease(g *goroutine, in Instr) {
	id := m.resolve(g, in.Ptr)
	if id == nil || id.kind != "object" {
		m.record("release_of_non_object", fmt.Sprintf("release of non-object %s", in.Ptr), in.Ptr)
		return
	}
	obj := id.obj
	if obj.State != StateLive {
		m.record("double_release", fmt.Sprintf("double release of object %s", obj.NameRef()), obj.NameRef())
		return
	}
	// A release is exclusive: the releasing name is the last owner. If other
	// names still refer to the object, that is a violation (surviving aliases).
	if obj.Aliases > 1 {
		m.record("release_with_aliases", fmt.Sprintf("release with %d surviving aliases", obj.Aliases-1), obj.NameRef())
	}
	if obj.Borrows > 0 {
		m.record("release_with_borrows", fmt.Sprintf("release with %d outstanding borrows", obj.Borrows), obj.NameRef())
	}
	obj.State = StateReleased
	obj.Owner = -1
	m.traceRelease(g, in, obj)
}

func (m *machine) doReturn(g *goroutine, in Instr) {
	f := g.cur()
	if f == nil {
		return
	}
	name := "<main>"
	if f.Fn != nil && f.Fn.Name != "" {
		name = f.Fn.Name
	}
	// the returned object is rebound to the caller's target name before
	// the frame's own bindings go out of scope
	var result *Object
	if id := m.resolve(g, in.Ptr); id != nil && id.kind == "object" {
		result = id.obj
	}
	target := f.ResultTarget
	// discharge the frame's outstanding borrows and aliases: the frame no
	// longer holds any identity, so its obligations are resolved.
	for _, id := range f.Env {
		if id == nil || id.kind != "object" {
			continue
		}
		if id.obj.Borrows > 0 {
			id.obj.Borrows--
		}
		id.obj.Aliases--
	}
	g.pop()
	// rebind the returned object in the caller's frame
	if result != nil && target != "" {
		if pf := g.cur(); pf != nil {
			if old, ok := pf.Env[target]; ok && old.kind == "object" && old.obj != result {
				old.obj.Aliases--
			}
			pf.Env[target] = &ident{kind: "object", obj: result}
			result.Aliases++
		}
	}
	m.traceReturn(g, name)
}

func (m *machine) doPanic(g *goroutine, in Instr) {
	// a panic unwinds the goroutine without discharging its obligations:
	// the panic path is not modelled, so any object still held is an
	// outstanding obligation at termination.
	g.Stack = nil
	g.Done = true
	m.tracePanic(g, in)
}

// doAdd arms a WaitGroup counter (wg.Add): the delta creates an
// obligation that a matching Signal must discharge.
func (m *machine) doAdd(g *goroutine, in Instr) {
	gd, ok := m.world.groupDecl(in.Ptr)
	if !ok {
		m.record("add_unknown_group", fmt.Sprintf("unknown WaitGroup %s", in.Ptr), in.Ptr)
		return
	}
	delta := in.Param
	if delta <= 0 {
		m.record("add_invalid_delta", fmt.Sprintf("WaitGroup %s Add(%d)", in.Ptr, delta), in.Ptr)
		return
	}
	gd.Counter += delta
	m.traceAdd(g, in)
}

// doCall enters the callee on the current goroutine: the callee's frame
// is pushed, its parameters bound to the caller's argument identities,
// and the caller's target name recorded as this frame's result target.
func (m *machine) doCall(g *goroutine, in Instr) {
	callee, ok := m.world.fun(in.Callee)
	if !ok {
		m.record("call_unknown", fmt.Sprintf("unknown callee %s", in.Callee), in.Callee)
		return
	}
	// resolve the arguments in the caller's frame before the callee's
	// frame becomes current
	args := make([]*ident, len(in.Args))
	for i, a := range in.Args {
		if id := m.resolve(g, a); id != nil {
			args[i] = id
			if id.kind == "object" {
				id.obj.Aliases++
				id.obj.Borrows++
			}
		}
	}
	f := &fstack{Fn: callee, Env: map[string]*ident{}, ResultTarget: in.Name}
	for i, p := range callee.Params {
		if i < len(args) && args[i] != nil {
			f.Env[p] = args[i]
		}
	}
	g.Stack = append(g.Stack, f)
	m.traceCall(g, in)
}

// retireAlias removes a retired object from the identity table.
func (m *machine) retireAlias(obj *Object) {
	if obj.Aliases <= 0 {
		m.world.objs[obj.ID] = nil
	}
}

func (m *machine) traceSignal(g *goroutine, in Instr) {
	m.trace = append(m.trace, fmt.Sprintf("G%d: %s.Done()", g.ID, in.Ptr))
}

func (m *machine) traceSend(g *goroutine, in Instr, obj *Object) {
	m.trace = append(m.trace, fmt.Sprintf("G%d: %s <- %s", g.ID, in.Ptr, obj.NameRef()))
}

func (m *machine) traceReceive(g *goroutine, in Instr, obj *Object) {
	m.trace = append(m.trace, fmt.Sprintf("G%d: %s = <-%s", g.ID, in.Name, in.Chan))
}

func (m *machine) traceRelease(g *goroutine, in Instr, obj *Object) {
	m.trace = append(m.trace, fmt.Sprintf("G%d: release %s", g.ID, obj.NameRef()))
}

func (m *machine) traceReturn(g *goroutine, name string) {
	m.trace = append(m.trace, fmt.Sprintf("G%d: return from %s", g.ID, name))
}

func (m *machine) tracePanic(g *goroutine, in Instr) {
	m.trace = append(m.trace, fmt.Sprintf("G%d: panic", g.ID))
}

func (m *machine) traceAdd(g *goroutine, in Instr) {
	m.trace = append(m.trace, fmt.Sprintf("G%d: %s.Add(%d)", g.ID, in.Ptr, in.Param))
}

func (m *machine) traceCall(g *goroutine, in Instr) {
	m.trace = append(m.trace, fmt.Sprintf("G%d: call %s(%s)", g.ID, in.Callee, strings.Join(in.Args, ", ")))
}

// hash renders a canonical form of the current state, for cycle
// cutoff in the scheduler.
func (m *machine) hash() string {
	var b strings.Builder
	ids := make([]int, 0, len(m.world.objs))
	for id := range m.world.objs {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		o := m.world.objs[id]
		if o == nil {
			continue
		}
		fmt.Fprintf(&b, "o:%d:%d:%d:%d:%d;", id, o.Generation, o.State, o.Aliases, o.Borrows)
	}
	gids := make([]int, 0, len(m.world.gs))
	for id := range m.world.gs {
		gids = append(gids, id)
	}
	sort.Ints(gids)
	for _, gid := range gids {
		g := m.world.gs[gid]
		f := g.cur()
		if f == nil {
			fmt.Fprintf(&b, "g%d:done;", gid)
			continue
		}
		names := make([]string, 0, len(f.Env))
		for n := range f.Env {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			id := f.Env[n]
			if id == nil {
				continue
			}
			fmt.Fprintf(&b, "g%d:%s=%s;", gid, n, id.ref())
		}
		fmt.Fprintf(&b, "g%d:pc(%s,%d);", gid, f.Fn.Name, f.PC)
	}
	for _, c := range m.world.chanList() {
		fmt.Fprintf(&b, "ch:%s:%d;", c.Name, len(c.Buf))
	}
	for _, gd := range m.world.groupList() {
		fmt.Fprintf(&b, "grp:%s:%d;", gd.Name, gd.Counter)
	}
	return b.String()
}

// ref renders an identity for the state hash.
func (i *ident) ref() string {
	if i == nil {
		return "<unbound>"
	}
	switch i.kind {
	case "object":
		if i.obj != nil {
			return fmt.Sprintf("@%d", i.obj.ID)
		}
	case "group":
		if i.group != nil {
			return fmt.Sprintf("@%s", i.group.Name)
		}
	case "channel":
		if i.ch != nil {
			return fmt.Sprintf("@%s", i.ch.Name)
		}
	}
	return "?"
}
