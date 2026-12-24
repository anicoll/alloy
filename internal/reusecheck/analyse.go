package reusecheck

import (
	"go/token"
	"go/types"
	"maps"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/load"
)

// Limits on the work for one function. Over them the function counts as not
// followed, which its callers list as a gap.
const (
	maxBlocks = 600
	maxVisits = 12        // of one block, three times that in a root package
	maxDepth  = 4         // of loads through loads
	maxWork   = 1_000_000 // see frame.work
	maxMade   = 100       // new objects that a caller would have to know
)

type analyser struct {
	prog      *load.Program
	roots     map[*ssa.Package]bool
	objects   map[object]*object
	summaries map[*ssa.Function]*summary // nil while in work, or if it has none
	resets    map[token.Pos]bool         // see truncations
	found     map[*ssa.Function]map[findingKey]*rawFinding
	gaps      map[gapKey]rawGap
	gapIn     map[gapKey]*ssa.Function
	assumed   map[string]bool
}

// A summary is what a caller has to know about a function. It names objects as
// the function does; see (*frame).apply.
type summary struct {
	exits   []*exit
	used    map[*object]step // read or written by the function
	written map[*object]bool // appended to, or an element was stored
	gaps    map[*object]rawGap
	puts    map[*object]bool // given back somewhere in the function
	waits   bool             // it waits for a goroutine or channel
}

// An exit is one way to leave a function. Ways that differ in what they gave
// back are kept apart, as in paths.
type exit struct {
	*state
	results []refs
	slot    map[*object]bool // new objects that are only in results
	made    []*object        // new objects that a caller can reach otherwise
}

// resultKey is the site of an object that a callee made.
type resultKey struct {
	call   ssa.Instruction
	callee *object // nil for all that result slot can be
	slot   int     // -1: something that code which is not followed stored
	stored place   // for slot -1: there
}

// anywhere is the site of an unknown object that stands for many: what is known
// about one of them says nothing about the others.
type anywhere string

type frame struct {
	*analyser
	fn     *ssa.Function
	sum    *summary
	loops  map[*ssa.BasicBlock]bool
	work   int                 // a measure of the time spent, the same in each run
	at     ssa.Instruction     // the one at hand
	inCall bool                // an effect of a callee is applied
	arg    ssa.Value           // the argument that it is on, if it is on one directly
	report bool                // the last pass, over states that no longer change
	hits   map[*rawFinding]int // for the block at hand, on how many of its paths
}

func (a *analyser) intern(o object) *object {
	if p := a.objects[o]; p != nil {
		return p
	}
	p := &object{}
	*p = o
	p.id = len(a.objects) + 1
	a.objects[o] = p
	return p
}

// loadedFrom names what p held before the function wrote to it.
func (a *analyser) loadedFrom(p place, at ssa.Instruction, buffer bool) *object {
	if p.obj.depth >= maxDepth || strings.Contains(p.path, "[]") {
		if at == nil {
			return a.intern(object{kind: unknown, site: anywhere(p.path)})
		}
		return a.intern(object{kind: unknown, site: at})
	}
	return a.intern(object{kind: loaded, parent: p.obj, path: p.path, buffer: buffer, depth: p.obj.depth + 1})
}

// summarise returns nil for a function that cannot be followed: it has no
// body, it calls itself, or it is too large.
func (a *analyser) summarise(fn *ssa.Function) *summary {
	if s, ok := a.summaries[fn]; ok {
		return s
	}
	a.summaries[fn] = nil
	if len(fn.Blocks) == 0 || len(fn.Blocks) > maxBlocks || fn.Syntax() != nil && fn.TypeParams().Len() > len(fn.TypeArgs()) {
		return nil
	}
	f := &frame{analyser: a, fn: fn, loops: loopBlocks(fn), sum: &summary{
		used: map[*object]step{}, written: map[*object]bool{}, gaps: map[*object]rawGap{}, puts: map[*object]bool{},
	}}
	if !f.run() {
		return nil
	}
	a.summaries[fn] = f.sum
	return f.sum
}

func (f *frame) run() bool {
	entry := newState()
	for _, p := range f.fn.Params {
		if tracked(p.Type()) {
			entry.regs[p] = refs{ref{obj: f.intern(object{kind: param, site: p})}: true}
		}
	}
	for _, v := range f.fn.FreeVars {
		entry.regs[v] = refs{ref{obj: f.intern(object{kind: param, site: v})}: true}
	}
	in := map[*ssa.BasicBlock]paths{f.fn.Blocks[0]: {"": entry}}
	visits, limit := map[*ssa.BasicBlock]int{}, maxVisits
	if f.roots[packageOf(f.fn)] {
		limit *= 3
	}
	work := []*ssa.BasicBlock{f.fn.Blocks[0]}
	queued := map[*ssa.BasicBlock]bool{f.fn.Blocks[0]: true}
	for len(work) > 0 {
		// The lowest index first: that is close to the order of the source.
		k := 0
		for i, b := range work {
			if b.Index < work[k].Index {
				k = i
			}
		}
		b := work[k]
		work = append(work[:k], work[k+1:]...)
		queued[b] = false
		if visits[b]++; visits[b] > limit {
			return false
		}
		for _, s := range f.block(in[b].states(), b) {
			if f.work += (len(s.mem) + len(s.regs)) * (1 + len(b.Succs)); f.work > maxWork {
				return false
			}
			for _, succ := range b.Succs {
				if panics(b, succ) {
					continue
				}
				if in[succ] == nil {
					in[succ] = paths{}
				}
				if in[succ].add(f.edge(s, b, succ), f.analyser) && !queued[succ] {
					queued[succ] = true
					work = append(work, succ)
				}
			}
		}
	}
	f.report = true
	ends := paths{}
	for _, b := range f.fn.Blocks {
		out := f.block(in[b].states(), b)
		ret, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return)
		if !ok {
			continue
		}
		for _, s := range out {
			// The results get a place in the state, so that they are joined
			// with the rest.
			results := map[ssa.Value]refs{}
			for i, v := range ret.Results {
				results[resultSlot{f.fn, i}] = f.get(s, v)
			}
			s.regs = results
			for o := range s.released {
				if !o.symbolic() {
					delete(s.released, o)
				}
			}
			ends.add(s, f.analyser)
		}
	}
	for _, s := range ends.states() {
		e := &exit{state: s, results: make([]refs, f.fn.Signature.Results().Len())}
		for i := range e.results {
			e.results[i] = s.regs[resultSlot{f.fn, i}]
		}
		f.prune(e)
		if len(e.made) > maxMade || len(e.mem) > maxMade {
			return false
		}
		f.sum.exits = append(f.sum.exits, e)
	}
	// Memory of the caller that an unknown call may have kept, and that goes
	// back here.
	for _, o := range sortedObjects(f.sum.gaps) {
		for p := range f.sum.puts {
			if o == p || o.buffer && o.within(p) || p.within(o) {
				f.note(f.sum.gaps[o])
				break
			}
		}
	}
	return true
}

// resultSlot stands for one result of the function at hand.
type resultSlot struct {
	*ssa.Function
	index int
}

// prune drops what a caller cannot reach, and what it can take as not known:
// new memory that leads to nothing the caller has.
func (f *frame) prune(exit *exit) {
	holds := map[*object][]content{}
	for p, c := range exit.mem {
		holds[p.obj] = append(holds[p.obj], c)
	}
	// matters: from o one gets to memory of the caller, of a pool, or to a
	// function.
	matters := map[*object]bool{}
	var look func(o *object, seen map[*object]bool) bool
	look = func(o *object, seen map[*object]bool) bool {
		if o.symbolic() || o.kind == acquired || o.kind == closure || matters[o] {
			return true
		}
		if seen[o] {
			return false
		}
		seen[o] = true
		for _, c := range holds[o] {
			for x := range c.refs {
				if look(x.obj, seen) {
					matters[o] = true
					return true
				}
			}
		}
		return false
	}
	keep := map[*object]bool{}
	var reach func(r refs)
	reach = func(r refs) {
		for x := range r {
			if x.obj.symbolic() || keep[x.obj] {
				continue
			}
			keep[x.obj] = true
			for _, c := range holds[x.obj] {
				reach(c.refs)
			}
		}
	}
	for _, r := range exit.results {
		reach(r)
	}
	for p, c := range exit.mem {
		if !p.obj.symbolic() {
			continue
		}
		if c.written == nil || p.obj.isGlobal() && standard(f.fn) {
			delete(exit.mem, p)
		} else {
			reach(c.refs)
		}
	}
	for p := range exit.mem {
		if !p.obj.symbolic() && (!keep[p.obj] || !look(p.obj, map[*object]bool{})) {
			delete(exit.mem, p)
		}
	}
	made, slot := map[*object]bool{}, map[*object]bool{}
	held := map[*object]bool{}
	for p, c := range exit.mem {
		for x := range c.refs {
			held[x.obj] = held[x.obj] || p.obj.symbolic()
		}
	}
	for _, r := range exit.results {
		for x := range r {
			if x.obj.ownResult() && !held[x.obj] {
				slot[x.obj] = true
			}
		}
	}
	exit.slot = slot
	add := func(r refs) {
		for x := range r {
			if o := x.obj.root(); !o.symbolic() && !slot[o] {
				made[o] = true
			}
		}
	}
	for _, r := range exit.results {
		add(r)
	}
	for p, c := range exit.mem {
		add(refs{ref{obj: p.obj}: true})
		add(c.refs)
	}
	exit.made = sortedObjects(made)
}

// edge is s with the phis of succ set for the way from b.
func (f *frame) edge(s *state, b, succ *ssa.BasicBlock) *state {
	out := s.clone()
	if c := caseTaken(b, succ); c != nil && c.Send != nil {
		f.share(out, f.get(s, c.Send), step{what: "sent on a channel", pos: c.Pos})
	}
	i := 0
	for i < len(succ.Preds) && succ.Preds[i] != b {
		i++
	}
	for _, instr := range succ.Instrs {
		phi, ok := instr.(*ssa.Phi)
		if !ok {
			break
		}
		if r := f.get(s, phi.Edges[i]); len(r) > 0 {
			out.regs[phi] = r
		} else {
			delete(out.regs, phi)
		}
	}
	return out
}

// panics reports the way from b that is only taken after a panic: recover did
// not return nil. The functions are checked as if nothing panics.
func panics(b, succ *ssa.BasicBlock) bool {
	cond, ok := b.Instrs[len(b.Instrs)-1].(*ssa.If)
	if !ok || b.Succs[0] == b.Succs[1] {
		return false
	}
	cmp, ok := cond.Cond.(*ssa.BinOp)
	if !ok {
		return false
	}
	call, ok := cmp.X.(*ssa.Call)
	if zero, isConst := cmp.Y.(*ssa.Const); !ok || !isConst || !zero.IsNil() {
		return false
	}
	if fn, ok := call.Call.Value.(*ssa.Builtin); !ok || fn.Name() != "recover" {
		return false
	}
	return cmp.Op == token.NEQ && succ == b.Succs[0] || cmp.Op == token.EQL && succ == b.Succs[1]
}

// caseTaken returns the case of a select that leads from b to succ, if that is
// known.
func caseTaken(b, succ *ssa.BasicBlock) *ssa.SelectState {
	cond, ok := b.Instrs[len(b.Instrs)-1].(*ssa.If)
	if !ok || b.Succs[0] != succ {
		return nil
	}
	eq, ok := cond.Cond.(*ssa.BinOp)
	if !ok || eq.Op != token.EQL {
		return nil
	}
	index, ok := eq.X.(*ssa.Extract)
	if !ok || index.Index != 0 {
		return nil
	}
	sel, ok := index.Tuple.(*ssa.Select)
	k, constant := eq.Y.(*ssa.Const)
	if !ok || !constant || k.Int64() < 0 || int(k.Int64()) >= len(sel.States) {
		return nil
	}
	return sel.States[k.Int64()]
}

func (f *frame) get(s *state, v ssa.Value) refs {
	switch v := v.(type) {
	case *ssa.Global:
		return refs{ref{obj: f.intern(object{kind: global, site: v})}: true}
	case *ssa.Function:
		return refs{ref{obj: f.intern(object{kind: closure, site: v})}: true}
	}
	return s.regs[v]
}

func (f *frame) set(s *state, v ssa.Value, r refs) {
	if len(r) == 0 || isError(v.Type()) {
		delete(s.regs, v)
	} else {
		s.regs[v] = r
	}
}

// make names a new object of at.
func (f *frame) make(s *state, kind objectKind, at ssa.Instruction, site any) refs {
	o := f.intern(object{kind: kind, site: site})
	f.start(s, at, map[*object]bool{o: true})
	return refs{ref{obj: o}: true}
}

// start forgets what s says about objects that at makes now.
func (f *frame) start(s *state, at ssa.Instruction, objs map[*object]bool) {
	if len(objs) == 0 {
		return
	}
	if f.loops[at.Block()] {
		s.remade(f.analyser, objs)
	}
	for p := range s.mem {
		if objs[p.obj] {
			delete(s.mem, p)
		}
	}
	for o := range objs {
		delete(s.released, o)
		delete(s.truncated, o)
		delete(s.shared, o)
	}
}

func extend(r refs, path string) refs {
	if len(r) == 0 {
		return nil
	}
	out := refs{}
	for x := range r {
		x.path += path
		out[x] = true
	}
	return out
}

func (f *frame) load(s *state, p place, t types.Type, at ssa.Instruction) refs {
	r := f.loadPlace(s, p, t, at)
	if strings.Contains(p.path, "[]") {
		return r.element()
	}
	return r
}

func (f *frame) loadPlace(s *state, p place, t types.Type, at ssa.Instruction) refs {
	if !holdsPointer(t) {
		return nil
	}
	if c, ok := s.mem[p]; ok {
		return c.refs
	}
	switch t.Underlying().(type) {
	case *types.Struct, *types.Array:
		var all refs
		for q, c := range s.mem {
			if q.obj == p.obj && strings.HasPrefix(q.path, p.path) {
				all = union(all, c.refs)
			}
		}
		return all
	}
	for i := len(p.path) - 1; i >= 0; i-- { // stored as part of a whole struct
		if p.path[i] == '.' || p.path[i] == '[' {
			if c, ok := s.mem[place{p.obj, p.path[:i] + "*"}]; ok {
				return c.refs.element()
			}
		}
	}
	if !tracked(t) || p.obj.kind == fresh || p.obj.kind == closure {
		return nil
	}
	return f.first(s, p, isBuffer(t), at)
}

// first names what p held before anything was stored there.
func (f *frame) first(s *state, p place, buffer bool, at ssa.Instruction) refs {
	r := refs{ref{obj: f.loadedFrom(p, at, buffer)}: true}
	if !strings.Contains(p.path, "[]") {
		s.mem[p] = content{refs: r, buffer: buffer}
	}
	return r
}

// dropStale leaves out of old the slices that now started over: the place holds
// what they became.
func dropStale(old, now refs) refs {
	objs := now.objects()
	out := refs{}
	for x := range old {
		if !x.gen.stale || !objs[x.obj] {
			out[x] = true
		}
	}
	return out
}

func (f *frame) store(s *state, p place, c content, strong bool, whole bool) {
	if strong && !p.obj.old && !strings.Contains(p.path, "[]") {
		if whole {
			for q, d := range s.mem {
				if q.obj == p.obj && strings.HasPrefix(q.path, p.path) {
					d.refs, d.written = nil, c.written
					s.mem[q] = d
				}
			}
			p.path += "*"
			if len(c.refs) == 0 {
				return
			}
		}
		s.mem[p] = c
		return
	}
	if whole {
		p.path += "*"
	}
	if len(c.refs) == 0 {
		return
	}
	have, ok := s.mem[p]
	if !ok && !p.obj.old && p.obj.kind != fresh && !strings.Contains(p.path, "[]") && !whole {
		have.refs = refs{ref{obj: f.loadedFrom(p, nil, c.buffer)}: true}
	}
	if !strings.Contains(p.path, "[]") { // elements stay
		have.refs = dropStale(have.refs, c.refs)
	}
	c.refs = union(have.refs, c.refs)
	c.buffer = c.buffer || have.buffer
	s.mem[p] = c
}

// block runs b on every state at once, and returns the states at its end.
func (f *frame) block(all []*state, b *ssa.BasicBlock) []*state {
	for _, instr := range b.Instrs {
		f.at, f.hits = instr, map[*rawFinding]int{}
		live := len(all)
		switch i := instr.(type) {
		case *ssa.Call:
			all = f.each(all, func(s *state) []*state { return f.call(s, i, &i.Call) })
		case *ssa.RunDefers:
			all = f.each(all, f.runDefers)
		default:
			for _, s := range all {
				f.instr(s, instr)
			}
		}
		for r, n := range f.hits {
			r.definite = r.definite && n >= live
		}
	}
	return all
}

// each replaces every state by what do makes of it.
func (f *frame) each(all []*state, do func(*state) []*state) []*state {
	var out []*state
	for _, s := range all {
		f.work += len(s.mem) + len(s.regs)
		out = append(out, do(s)...)
	}
	if len(out) <= len(all) {
		return out
	}
	p := paths{}
	for _, s := range out {
		p.add(s, f.analyser)
	}
	return p.states()
}

func (f *frame) instr(s *state, instr ssa.Instruction) {
	switch i := instr.(type) {
	case *ssa.Alloc, *ssa.MakeSlice, *ssa.MakeMap, *ssa.MakeChan:
		f.set(s, instr.(ssa.Value), f.make(s, fresh, instr, instr))
	case *ssa.MakeClosure:
		r := f.make(s, closure, instr, instr)
		for x := range r {
			for n, v := range i.Bindings {
				s.mem[place{x.obj, "#" + strconv.Itoa(n)}] = content{refs: f.get(s, v)}
			}
		}
		f.set(s, i, r)
	case *ssa.FieldAddr:
		f.set(s, i, extend(f.get(s, i.X), "."+strconv.Itoa(i.Field)))
	case *ssa.IndexAddr:
		f.set(s, i, extend(f.get(s, i.X), "[]"))
	case *ssa.Field:
		f.setIf(s, i, f.get(s, i.X).element())
	case *ssa.Index:
		f.setIf(s, i, f.get(s, i.X).element())
	case *ssa.UnOp:
		switch i.Op {
		case token.MUL:
			from := f.get(s, i.X)
			f.work += len(from) * len(from)
			f.use(s, from, instr, "read")
			var r refs
			for x := range from {
				r = union(r, f.load(s, place{x.obj, x.path}, i.Type(), instr))
			}
			f.set(s, i, r)
		case token.ARROW:
			f.wait(s)
			f.setIf(s, i, f.make(s, unknown, instr, instr))
		}
	case *ssa.Store:
		f.storeTo(s, i)
	case *ssa.MapUpdate:
		m := f.get(s, i.Map)
		f.use(s, m, instr, "written")
		for x := range m {
			for _, v := range []ssa.Value{i.Key, i.Value} {
				f.store(s, place{x.obj, x.path + "[]"}, content{f.get(s, v), instr, isBuffer(v.Type())}, false, false)
			}
		}
	case *ssa.Lookup:
		m := f.get(s, i.X)
		f.use(s, m, instr, "read")
		var r refs
		for x := range m {
			r = union(r, s.mem[place{x.obj, x.path + "[]"}].refs)
			if x.obj.kind != fresh {
				r = union(r, refs{ref{obj: f.intern(object{kind: unknown, site: instr})}: true})
			}
		}
		if holdsPointer(i.Type()) {
			f.set(s, i, r.element())
		}
	case *ssa.Range:
		f.use(s, f.get(s, i.X), instr, "read")
		f.set(s, i, f.get(s, i.X))
	case *ssa.Next:
		var r refs
		for x := range f.get(s, i.Iter) {
			r = union(r, s.mem[place{x.obj, x.path + "[]"}].refs)
			if x.obj.kind != fresh {
				r = union(r, refs{ref{obj: f.intern(object{kind: unknown, site: instr})}: true})
			}
		}
		f.set(s, i, r.element())
	case *ssa.Extract:
		if t, ok := i.Tuple.(*ssa.Call); ok {
			f.setIf(s, i, s.regs[slot{t, i.Index}])
		} else {
			f.setIf(s, i, f.get(s, i.Tuple))
		}
	case *ssa.ChangeType:
		f.set(s, i, f.get(s, i.X))
	case *ssa.ChangeInterface:
		f.set(s, i, f.get(s, i.X))
	case *ssa.MakeInterface:
		f.set(s, i, f.get(s, i.X))
	case *ssa.TypeAssert:
		r := f.get(s, i.X)
		if name := typeName(i.AssertedType); name != nil {
			out := refs{}
			for x := range r {
				if x.obj.symbolic() && x.path == "" {
					x.as = name
				}
				out[x] = true
			}
			r = out
		}
		f.setIf(s, i, r)
	case *ssa.SliceToArrayPointer:
		f.set(s, i, f.get(s, i.X))
	case *ssa.Convert:
		from := f.get(s, i.X)
		if isSlice(i.X.Type()) || isSlice(i.Type()) { // []byte to string and back copies
			f.use(s, from, instr, "read")
			f.set(s, i, nil)
			if isSlice(i.Type()) {
				f.set(s, i, f.make(s, fresh, instr, instr))
			}
		} else {
			f.set(s, i, from)
		}
	case *ssa.Slice:
		f.slice(s, i)
	case *ssa.Send:
		f.use(s, f.get(s, i.Chan), instr, "used")
		f.use(s, f.get(s, i.X), instr, "sent")
		f.share(s, f.get(s, i.X), step{what: "sent on a channel", pos: position(instr)})
	case *ssa.Select:
		f.wait(s)
		for _, c := range i.States {
			if c.Send != nil { // shared in edge, if this case is taken
				f.use(s, f.get(s, c.Send), instr, "sent")
			}
		}
		f.set(s, i, f.make(s, unknown, instr, instr))
	case *ssa.Go:
		var all refs
		for _, v := range i.Call.Args {
			all = union(all, f.get(s, v))
		}
		if i.Call.IsInvoke() || i.Call.StaticCallee() == nil || len(f.get(s, i.Call.Value)) > 0 {
			for x := range f.get(s, i.Call.Value) {
				all = union(all, refs{x: true})
				for p, c := range s.mem {
					if p.obj == x.obj && x.obj.kind == closure {
						for y := range c.refs { // the variables that it captures
							all = union(all, refs{y: true})
							all = union(all, s.mem[place{y.obj, y.path}].refs)
						}
					}
				}
			}
		}
		f.use(s, all, instr, "given to a goroutine")
		f.share(s, all, step{what: "given to a goroutine", pos: position(instr)})
		// When it runs is not known, so a Put there is not compared with uses here.
		if fn, _ := f.callee(s, &i.Call); fn != nil {
			if sum := f.summarise(fn); sum != nil && len(sum.puts) > 0 {
				f.note(rawGap{callee: "Put in a goroutine", step: step{what: "started", pos: position(instr)}})
			}
		}
	case *ssa.Defer:
		s.deferred[i] = true
	case *ssa.Return:
		f.leave(s, i)
	}
}

// typeName returns the name of T for a type T or *T that is no interface.
func typeName(t types.Type) *types.TypeName {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := types.Unalias(t).(*types.Named); ok && !types.IsInterface(n) {
		return n.Obj()
	}
	return nil
}

func (f *frame) setIf(s *state, v ssa.Value, r refs) {
	if !holdsPointer(v.Type()) {
		r = nil
	}
	f.set(s, v, r)
}

func (f *frame) storeTo(s *state, i *ssa.Store) {
	to := f.get(s, i.Addr)
	f.use(s, to, i, "written")
	whole := false
	switch i.Val.Type().Underlying().(type) {
	case *types.Struct, *types.Array:
		whole = true
	}
	for x := range to {
		f.touch(s, x, false)
		f.store(s, place{x.obj, x.path}, content{f.get(s, i.Val), i, isBuffer(i.Val.Type())}, len(to) == 1, whole)
	}
}

// touch records a write to an element, by append or otherwise.
func (f *frame) touch(s *state, x ref, append bool) {
	if x.obj.symbolic() {
		f.sum.written[x.obj] = true
	}
	if t, ok := s.truncated[x.obj]; ok && !x.gen.stale && !t.dirty && (append || !t.part) {
		t.dirty = true
		s.truncated[x.obj] = t
	}
}

func (f *frame) slice(s *state, i *ssa.Slice) {
	from := f.get(s, i.X)
	if !f.resets[i.Pos()] || !isSlice(i.X.Type()) {
		if full(i) { // x[:0:0]: an append to it makes a new array
			from = nil
		}
		f.set(s, i, from)
		return
	}
	if u, ok := i.X.(*ssa.UnOp); ok {
		for x := range f.get(s, u.X) {
			if strings.Contains(x.path, "[]") { // one of many buffers
				f.set(s, i, from)
				return
			}
		}
	}
	at := step{what: "truncated for reuse", pos: i.Pos()}
	high, ok := i.High.(*ssa.Const)
	part := !ok || high.Int64() != 0
	out := refs{}
	for x := range from {
		if x.path != "" { // an array in a struct
			out[x] = true
			continue
		}
		f.truncate(s, x.obj, truncation{step: at, must: len(from) == 1, part: part}, i)
		x.gen = generation{at: i}
		out[x] = true
	}
	f.set(s, i, out)
}

// truncate makes every ref to o stale. The one that goes on in use gets a new
// generation from the caller.
func (f *frame) truncate(s *state, o *object, t truncation, at ssa.Instruction) {
	s.rewrite(func(r ref) ref {
		if r.obj == o {
			r.gen = generation{at, true}
		}
		return r
	})
	s.truncated[o] = t
}

func (f *frame) share(s *state, r refs, at step) {
	for x := range r {
		s.shared[x.obj] = at
	}
}

func (f *frame) wait(s *state) {
	f.sum.waits = true
	clear(s.shared)
}

func (f *frame) runDefers(s *state) []*state {
	var list []*ssa.Defer
	for d := range s.deferred {
		list = append(list, d)
	}
	sortDefers(list)
	all := []*state{s}
	for _, d := range list {
		all = f.each(all, func(s *state) []*state {
			if s.deferred[d] {
				return f.call(s, d, &d.Call)
			}
			return append(f.call(s.clone(), d, &d.Call), s)
		})
	}
	return all
}

// slot is one result of a call that has several.
type slot struct {
	*ssa.Call
	index int
}

func loopBlocks(fn *ssa.Function) map[*ssa.BasicBlock]bool {
	in := map[*ssa.BasicBlock]bool{}
	for _, b := range fn.Blocks {
		for _, head := range b.Succs {
			if !head.Dominates(b) {
				continue
			}
			body := map[*ssa.BasicBlock]bool{head: true}
			for work := []*ssa.BasicBlock{b}; len(work) > 0; {
				x := work[len(work)-1]
				work = work[:len(work)-1]
				if !body[x] {
					body[x] = true
					work = append(work, x.Preds...)
				}
			}
			maps.Copy(in, body)
		}
	}
	return in
}

func isSlice(t types.Type) bool {
	_, ok := t.Underlying().(*types.Slice)
	return ok
}

// isError: errors are not followed. They rarely lead to a buffer, and often come
// out of a struct next to one.
func isError(t types.Type) bool { return types.Identical(t, types.Universe.Lookup("error").Type()) }

func isBuffer(t types.Type) bool {
	return isSlice(t) || types.TypeString(t, nil) == "*bytes.Buffer"
}

// tracked reports a type that can lead to memory which someone may write to.
func tracked(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return holdsPointer(t) && !(ok && b.Info()&types.IsString != 0)
}

// holdsPointer also holds for a string, which unsafe can make from a buffer.
func holdsPointer(t types.Type) bool {
	switch t := t.Underlying().(type) {
	case *types.Basic:
		return t.Kind() == types.UnsafePointer || t.Info()&types.IsString != 0
	case *types.Struct:
		for v := range t.Fields() {
			if holdsPointer(v.Type()) {
				return true
			}
		}
		return false
	case *types.Array:
		return holdsPointer(t.Elem())
	case *types.Tuple:
		return true
	}
	return true
}
