package reusecheck

import (
	"cmp"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// Functions that are taken at their documentation: they read or write what
// they are given during the call, and keep nothing. Each use is listed in the
// report as an assumption.
var keepNothing = map[string]bool{
	"(io.Writer).Write": true, "(io.Reader).Read": true, "(io.ReaderAt).ReadAt": true, "(io.WriterAt).WriteAt": true,
	"(io.StringWriter).WriteString": true, "(net.Conn).Write": true, "(net.Conn).Read": true,
	"(net/http.ResponseWriter).Write": true, "(hash.Hash).Write": true, "(hash.Hash32).Write": true, "(hash.Hash64).Write": true,
	"encoding/json.Marshal": true, "encoding/json.Unmarshal": true, "encoding/json.Valid": true,
	"(*encoding/json.Encoder).Encode": true, "(*encoding/json.Decoder).Decode": true,
	"io.Copy": true, "io.CopyN": true, "io.CopyBuffer": true, "io.ReadFull": true, "io.ReadAtLeast": true, "io.WriteString": true,
	"(*sync.Mutex).Lock": true, "(*sync.Mutex).Unlock": true, "(*sync.RWMutex).Lock": true, "(*sync.RWMutex).Unlock": true,
	"(*sync.RWMutex).RLock": true, "(*sync.RWMutex).RUnlock": true, "(*sync.WaitGroup).Add": true, "(*sync.WaitGroup).Done": true,
	"runtime.KeepAlive": true, "runtime.SetFinalizer": true,
}

// keepNothingIn lists packages of which that holds for every function.
var keepNothingIn = []string{"fmt.Print", "fmt.Fprint", "fmt.Sprint", "fmt.Sscan", "log.Print", "log.Fatal", "log.Panic", "strconv.", "unicode/", "math/", "hash/crc32.", "crypto/sha256.Sum"}

func documented(name string) bool {
	if strings.Contains(name, ".Append") {
		return false // the result is the argument
	}
	return keepNothing[name] || slices.ContainsFunc(keepNothingIn, func(p string) bool { return strings.HasPrefix(name, p) })
}

func calleeName(c *ssa.CallCommon) string {
	if c.IsInvoke() {
		return "(" + types.TypeString(c.Value.Type(), nil) + ")." + c.Method.Name()
	}
	if fn := c.StaticCallee(); fn != nil {
		if o := fn.Origin(); o != nil {
			fn = o
		}
		return fn.String()
	}
	return "a function value"
}

// call returns the states after the call: s itself, unless the callee can leave
// in ways that differ in what they gave back.
func (f *frame) call(s *state, at ssa.CallInstruction, c *ssa.CallCommon) []*state {
	f.at = at
	if b, ok := c.Value.(*ssa.Builtin); ok {
		f.builtin(s, at, c, b.Name())
		return []*state{s}
	}
	name := calleeName(c)
	switch name {
	case "(*sync.Pool).Get":
		f.result(s, at, 0, f.make(s, acquired, at, at))
		return []*state{s}
	case "(*sync.Pool).Put":
		f.release(s, f.get(s, c.Args[1]), true, step{what: "put back", pos: position(at)}, at)
		return []*state{s}
	}
	if strings.HasSuffix(name, ").Wait") {
		f.wait(s)
	}
	if fn, bound := f.callee(s, c); fn != nil && !documented(name) {
		if sum := f.summarise(fn); sum != nil {
			var out []*state
			for i, e := range sum.exits {
				t := s
				if i < len(sum.exits)-1 {
					t = s.clone()
				}
				f.apply(t, at, c, fn, sum, e, bound)
				out = append(out, t)
			}
			return out
		}
	}
	f.outside(s, at, c, name)
	return []*state{s}
}

// callee returns the function that c calls, or nil if that is not known, and
// the closure object that has its bindings.
func (f *frame) callee(s *state, c *ssa.CallCommon) (*ssa.Function, *object) {
	if c.IsInvoke() {
		return nil, nil
	}
	if fn := c.StaticCallee(); fn != nil {
		if _, ok := c.Value.(*ssa.MakeClosure); !ok {
			return fn, nil
		}
	}
	r := f.get(s, c.Value)
	if len(r) != 1 {
		return nil, nil
	}
	for x := range r {
		if x.path == "" {
			return functionOf(x.obj), x.obj
		}
	}
	return nil, nil
}

func functionOf(o *object) *ssa.Function {
	if o.kind != closure {
		return nil
	}
	switch site := o.site.(type) {
	case *ssa.Function:
		return site
	case *ssa.MakeClosure:
		return site.Fn.(*ssa.Function)
	case resultKey:
		if site.callee != nil {
			return functionOf(site.callee)
		}
	}
	return nil
}

// result sets result i of the call.
func (f *frame) result(s *state, at ssa.CallInstruction, i int, r refs) {
	call, ok := at.(*ssa.Call)
	if !ok {
		return
	}
	if isError(at.Common().Signature().Results().At(i).Type()) {
		return
	}
	if at.Common().Signature().Results().Len() > 1 {
		f.set(s, slot{call, i}, r)
	} else {
		f.set(s, call, r)
	}
}

func (f *frame) builtin(s *state, at ssa.CallInstruction, c *ssa.CallCommon, name string) {
	switch name {
	case "append":
		f.append(s, at, c)
	case "copy":
		f.use(s, f.get(s, c.Args[1]), at, "copied from")
		to := f.get(s, c.Args[0])
		f.use(s, to, at, "written")
		for x := range to {
			f.touch(s, x, false)
			for y := range f.get(s, c.Args[1]) {
				if d, ok := s.mem[place{y.obj, y.path + "[]"}]; ok {
					f.store(s, place{x.obj, x.path + "[]"}, content{d.refs, at, d.buffer}, false, false)
				}
			}
		}
	case "clear", "delete":
		f.use(s, f.get(s, c.Args[0]), at, "written")
		if name == "clear" {
			for x := range f.get(s, c.Args[0]) {
				delete(s.mem, place{x.obj, x.path + "[]"})
			}
		}
	case "String", "StringData", "Slice", "SliceData", "Add":
		var r refs
		for x := range f.get(s, c.Args[0]) {
			x.path = strings.TrimSuffix(x.path, "[]")
			if r == nil {
				r = refs{}
			}
			r[x] = true
		}
		f.result(s, at, 0, r)
	case "ssa:wrapnilchk":
		f.result(s, at, 0, f.get(s, c.Args[0]))
	case "print", "println", "len", "cap", "close", "panic", "min", "max", "real", "imag", "complex", "recover":
	}
}

func (f *frame) append(s *state, at ssa.CallInstruction, c *ssa.CallCommon) {
	base := f.get(s, c.Args[0])
	f.use(s, base, at, "appended to")
	added := f.get(s, c.Args[1])
	f.use(s, added, at, "copied from")
	out := refs{}
	if len(base) == 0 {
		out = f.make(s, fresh, at, at)
	}
	for x := range base {
		f.touch(s, x, true)
		if !x.gen.stale {
			x.gen = generation{at: at}
		}
		out[x] = true
	}
	for y := range added {
		d, ok := s.mem[place{y.obj, y.path + "[]"}]
		if !ok {
			continue
		}
		for x := range out {
			f.store(s, place{x.obj, x.path + "[]"}, content{d.refs, at, d.buffer}, false, false)
		}
	}
	f.result(s, at, 0, out)
}

// outside handles a call that is not followed.
func (f *frame) outside(s *state, at ssa.CallInstruction, c *ssa.CallCommon, name string) {
	args := c.Args
	if c.IsInvoke() {
		args = append([]ssa.Value{c.Value}, args...)
	}
	keeps := !documented(name)
	if !c.IsInvoke() { // a caller may know the function and what it captured
		for x := range f.get(s, c.Value) {
			f.gap(x.obj, rawGap{callee: name, step: step{what: "called", pos: position(at)}})
		}
	}
	for _, v := range args {
		r := f.get(s, v)
		all := r
		for range 3 { // the elements, and theirs
			for x := range all {
				all = union(all, s.mem[place{x.obj, x.path + "[]"}].refs)
			}
		}
		for x := range r {
			if x.obj.kind == fresh && !isSlice(v.Type()) {
				all = union(all, s.mem[place{x.obj, x.path}].refs)
			}
		}
		f.use(s, all, at, "passed to "+name)
		if !keeps {
			f.assume(name)
			continue
		}
		if f.report {
			all = union(all, s.held(all, anything))
		}
		for x := range all {
			f.gap(x.obj, rawGap{callee: name, step: step{what: "passed to " + name, pos: position(at)}})
		}
		if _, ok := v.Type().Underlying().(*types.Pointer); !ok {
			continue
		}
		stored, now := map[*object]bool{}, map[place]content{}
		for x := range r { // it can store anything there
			for p, d := range s.mem {
				if p.obj == x.obj && len(d.refs) > 0 && !strings.HasPrefix(p.path, "#") {
					o := f.intern(object{kind: unknown, site: resultKey{call: at, slot: -1, stored: p}})
					stored[o] = true
					d.refs = refs{ref{obj: o}: true}
					d.written = nil
					now[p] = d
				}
			}
		}
		f.start(s, at, stored)
		maps.Copy(s.mem, now)
	}
	results := c.Signature().Results()
	for i := range results.Len() {
		var r refs
		if tracked(results.At(i).Type()) {
			r = f.make(s, unknown, at, resultKey{call: at, slot: i})
		}
		f.result(s, at, i, r)
	}
	if strings.HasSuffix(name, ").Sum") && len(c.Args) > 0 { // hash.Hash: appends to its argument
		f.result(s, at, 0, f.get(s, c.Args[len(c.Args)-1]))
	}
}

func anything(*object) bool { return true }

// apply replays on s what the summary says that fn does.
func (f *frame) apply(s *state, at ssa.CallInstruction, c *ssa.CallCommon, fn *ssa.Function, sum *summary, exit *exit, bound *object) {
	names := map[*object]refs{}
	news := map[*object]bool{}
	create := func(kind objectKind, key resultKey) refs {
		o := f.intern(object{kind: kind, site: key})
		news[o] = true
		return refs{ref{obj: o}: true}
	}
	// What one result can be gets one name: the caller cannot tell the cases
	// apart, and does not need to.
	for i, r := range exit.results {
		kind, n := made, 0
		for o := range r.objects() {
			if !exit.slot[o] {
				continue
			}
			n++
			if o.kind == acquired || o.kind == unknown && kind == made {
				kind = o.kind
			}
		}
		if n == 0 {
			continue
		}
		one := create(kind, resultKey{call: at, slot: i})
		for o := range r.objects() {
			if exit.slot[o] && names[o] == nil {
				names[o] = one
			} else if exit.slot[o] { // in two results, or in either of them
				names[o] = names[o].element()
			}
		}
	}
	for _, o := range exit.made {
		if fn := functionOf(o); fn != nil && o.site == any(fn) {
			names[o] = refs{ref{obj: o}: true}
			continue
		}
		kind := o.kind
		if kind == fresh {
			kind = made
		}
		names[o] = create(kind, resultKey{call: at, callee: o})
	}
	f.start(s, at, news)
	var name func(o *object) refs
	name = func(o *object) refs {
		if r, ok := names[o]; ok {
			return r
		}
		names[o] = nil
		var r refs
		switch o.kind {
		case param:
			switch v := o.site.(type) {
			case *ssa.Parameter:
				if i := slices.Index(fn.Params, v); i >= 0 && i < len(c.Args) {
					r = f.get(s, c.Args[i])
				}
			case *ssa.FreeVar:
				if i := slices.Index(fn.FreeVars, v); i >= 0 && bound != nil {
					r = s.mem[place{bound, "#" + strconv.Itoa(i)}].refs
				}
			}
		case global:
			r = refs{ref{obj: o}: true}
		case loaded:
			for x := range name(o.parent) {
				p := place{x.obj, x.path + o.path}
				if o.isGlobal() || x.obj.kind != fresh && x.obj.kind != closure || s.has(p) {
					if c, ok := s.mem[p]; ok && strings.Contains(p.path, "[]") {
						r = union(r, c.refs.element())
					} else if ok {
						r = union(r, c.refs)
					} else {
						r = union(r, f.first(s, p, o.buffer, at))
					}
				}
			}
		}
		names[o] = r
		return r
	}
	// possible: x is not behind a type assertion that fails for this argument.
	possible := func(x ref) bool {
		v, ok := x.obj.site.(*ssa.Parameter)
		if x.as == nil || !ok {
			return true
		}
		i := slices.Index(fn.Params, v)
		if i < 0 || i >= len(c.Args) {
			return true
		}
		m, ok := c.Args[i].(*ssa.MakeInterface)
		return !ok || typeName(m.X.Type()) == nil || typeName(m.X.Type()) == x.as
	}
	translate := func(r refs) refs {
		var out refs
		for x := range r {
			if !possible(x) {
				continue
			}
			for y := range name(x.obj) {
				y.path += x.path
				y.elem = y.elem || x.elem
				if x.gen != (generation{}) {
					y.gen = x.gen
				}
				if out == nil {
					out = refs{}
				}
				out[y] = true
			}
		}
		return out
	}

	// Name everything on the state before the call.
	type put struct {
		of   *object
		r    refs
		must bool
		step step
	}
	var puts []put
	released := map[*object]bool{}
	for _, o := range sortedObjects(exit.released) {
		r := exit.released[o]
		if !o.symbolic() || !possible(ref{obj: o, as: r.as}) {
			continue
		}
		inside := false
		for p := range exit.released {
			inside = inside || o.within(p)
		}
		released[o] = true
		if !inside {
			inner := r.step
			puts = append(puts, put{o, name(o), r.must, step{"put back by " + f.short(fn), position(at), &inner}})
		}
	}
	type use struct {
		of   *object
		r    refs
		step step
	}
	var uses []use
	for _, o := range sortedObjects(sum.used) {
		if !released[o] {
			inner := sum.used[o]
			uses = append(uses, use{o, name(o), step{inner.what + " by " + f.short(fn), position(at), &inner}})
		}
	}
	var writes []refs
	for _, o := range sortedObjects(sum.written) {
		writes = append(writes, name(o))
	}
	gaps := map[*object]rawGap{}
	for _, o := range sortedObjects(sum.gaps) {
		g := sum.gaps[o]
		for x := range name(o) {
			inner := g.step
			gaps[x.obj] = rawGap{g.callee, step{"passed to " + f.short(fn), position(at), &inner}}
		}
	}
	for _, o := range sortedObjects(exit.shared) {
		e := exit.shared[o]
		// A type that keeps a goroutine for its values stops it in its own way.
		for x := range name(o) {
			gaps[x.obj] = rawGap{f.short(fn), step{e.what + " by " + f.short(fn), position(at), &e}}
		}
	}
	type cut struct {
		objs refs
		t    truncation
	}
	var cuts []cut
	for _, o := range sortedObjects(exit.truncated) {
		if t := exit.truncated[o]; o.symbolic() && t.must {
			t.step.inner = &step{what: "called", pos: position(at)}
			cuts = append(cuts, cut{name(o), t})
		}
	}
	type set struct {
		p     place
		c     content
		only  bool
		whole bool
	}
	var sets []set
	for p, d := range exit.mem {
		if p.obj.symbolic() && d.written == nil {
			continue
		}
		to := name(p.obj)
		d.refs = translate(d.refs)
		if d.written != nil {
			d.written = at
		}
		for x := range to {
			q := place{x.obj, x.path + p.path}
			whole := strings.HasSuffix(q.path, "*")
			q.path = strings.TrimSuffix(q.path, "*")
			e := d
			if have, ok := s.mem[q]; ok && len(have.refs) == len(d.refs) && len(union(have.refs, d.refs)) == len(d.refs) {
				e.written = have.written // it held this already
			}
			sets = append(sets, set{q, e, len(to) == 1 && !merged(names, p.obj, x.obj), whole})
		}
	}
	results := make([]refs, len(exit.results))
	for i, r := range exit.results {
		results[i] = translate(r)
	}

	argument := func(o *object) ssa.Value {
		if v, ok := o.site.(*ssa.Parameter); ok && o.kind == param {
			if i := slices.Index(fn.Params, v); i >= 0 && i < len(c.Args) {
				return c.Args[i]
			}
		}
		return nil
	}
	f.inCall = true
	defer func() { f.inCall = false }()
	for _, p := range puts {
		f.arg = argument(p.of)
		f.release(s, p.r, p.must, p.step, at)
	}
	for _, u := range uses {
		f.arg = argument(u.of)
		if len(puts) == 0 || !releasedHere(s, u.r, puts[0].step) {
			f.useStep(s, u.r, u.step, true)
		}
	}
	for _, r := range writes {
		for x := range r {
			f.touch(s, x, true)
		}
	}
	for _, t := range cuts {
		for x := range t.objs {
			t.t.must = len(t.objs) == 1
			f.truncate(s, x.obj, t.t, at)
		}
	}
	if sum.waits && !standard(fn) {
		f.wait(s)
	}
	slices.SortFunc(sets, func(a, b set) int { return cmp.Compare(len(a.p.path), len(b.p.path)) })
	for _, x := range sets {
		f.store(s, x.p, x.c, x.only, x.whole)
	}
	if !f.report {
		gaps = nil // see gap
	}
	for _, o := range sortedObjects(gaps) {
		f.gap(o, gaps[o])
		for _, p := range sortedObjects(s.held(refs{ref{obj: o}: true}, anything).objects()) {
			f.gap(p, gaps[o])
		}
	}
	for i, r := range results {
		f.result(s, at, i, r)
	}
}

// merged reports whether another object of the callee has the name of o too.
func merged(names map[*object]refs, o, to *object) bool {
	for p, r := range names {
		if p != o && !p.symbolic() && len(r) == 1 && r[ref{obj: to}] {
			return true
		}
	}
	return false
}

func releasedHere(s *state, r refs, at step) bool {
	for x := range r {
		if rel, ok := s.released[x.obj]; ok && rel.step.pos == at.pos {
			return true
		}
	}
	return false
}

func (s *state) has(p place) bool { _, ok := s.mem[p]; return ok }

func standard(fn *ssa.Function) bool {
	return fn.Pkg != nil && !strings.Contains(strings.SplitN(fn.Pkg.Pkg.Path(), "/", 2)[0], ".")
}
