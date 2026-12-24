package reusecheck

import (
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ssa"
)

// An object is a piece of memory, named by where it comes from: the
// instruction that made it, a parameter, a package variable, or the place it
// was loaded from. Objects are interned, so two names are equal pointers.
type object struct {
	kind   objectKind
	site   any     // what made it: an ssa.Value, ssa.Instruction or resultKey
	parent *object // loaded: the object that it was loaded from
	path   string  // loaded: the place in parent
	old    bool    // made by an earlier run of site, in a loop
	buffer bool    // loaded: see content.buffer
	depth  int     // loaded: the number of parents
	id     int     // in the order in which objects are met
}

type objectKind uint8

const (
	fresh    objectKind = iota // made here; what is not in the state is zero
	made                       // made by a callee; what is not in the state is not known
	acquired                   // taken from a pool
	unknown                    // comes from code or a container that is not followed
	param                      // what a parameter or captured variable holds on entry
	global                     // a package variable
	loaded                     // what a place in another object held first
	closure                    // a function value; its bindings are at "#0", "#1", ...
)

// root is what o was loaded from, through any number of loads.
func (o *object) root() *object {
	for o.kind == loaded {
		o = o.parent
	}
	return o
}

// symbolic reports an object that a caller can name too.
func (o *object) symbolic() bool {
	k := o.root().kind
	return k == param || k == global
}

// outlives reports whether what is stored in o can be read after the function
// returns.
func (o *object) outlives() bool { return o.symbolic() || o.root().kind == unknown }

func (o *object) isGlobal() bool { return o.root().kind == global }

// ownResult reports an object that takes the name of the result it is in.
func (o *object) ownResult() bool {
	return !o.symbolic() && o.kind != loaded && o.kind != closure
}

// within reports whether o was loaded from p, directly or not.
func (o *object) within(p *object) bool {
	for ; o.kind == loaded; o = o.parent {
		if o.parent == p {
			return true
		}
	}
	return false
}

// A ref is one thing that a value can point to. The generation changes when a
// slice is appended to or truncated for reuse, so that two slices of one object
// with the same generation certainly share an array.
type ref struct {
	obj  *object
	path string
	gen  generation
	// as is the type that a type assertion found, for an object of the caller.
	// If the caller passes another type, the way behind it is not taken.
	as *types.TypeName
	// elem: it was read from a slice, an array, a map or a struct that is not
	// followed field by field, so this may be another part than it seems.
	elem bool
}

type generation struct {
	at    ssa.Instruction // the append or the truncation, nil at first
	stale bool            // the array was truncated by at after this ref was made
}

type refs map[ref]bool

func (r refs) objects() map[*object]bool {
	out := map[*object]bool{}
	for x := range r {
		out[x.obj] = true
	}
	return out
}

// element marks r as a part of something that is not followed part by part.
func (r refs) element() refs {
	out := refs{}
	for x := range r {
		x.elem = true
		out[x] = true
	}
	return out
}

func (r refs) has(o *object) bool {
	for x := range r {
		if x.obj == o {
			return true
		}
	}
	return false
}

func union(a, b refs) refs {
	if len(a) == 0 {
		return b
	}
	grown := false
	for x := range b {
		if !a[x] {
			if !grown {
				a, grown = maps.Clone(a), true
			}
			a[x] = true
		}
	}
	return a
}

type place struct {
	obj  *object
	path string
}

type content struct {
	refs refs
	// written is the instruction in this function that stored it, if any.
	written ssa.Instruction
	// buffer: the place holds a slice or a *bytes.Buffer, so whoever has the
	// object next can write to its array. Other pointers in a pooled value
	// often lead to memory that is shared and not written to.
	buffer bool
}

// A step is one event on the way to a finding.
type step struct {
	what  string
	pos   token.Pos
	inner *step // the event itself, when pos is a call that leads to it
}

type release struct {
	step  step
	must  bool             // on every path to here
	group map[*object]bool // what the released value could be
	gens  map[generation]bool
	as    *types.TypeName // see ref
	// content: it was in the value that was put back.
	content bool
	// value is what was put back, where that is one value of the function. It
	// tells x from y where each can be either of two objects.
	value ssa.Value
}

type truncation struct {
	step  step
	must  bool
	dirty bool // written to since
	part  bool // some elements are kept, so only an append starts it over
}

// state is what is known at one point of a function.
type state struct {
	regs      map[ssa.Value]refs
	mem       map[place]content
	released  map[*object]release
	truncated map[*object]truncation
	shared    map[*object]step    // given to a goroutine or channel, with no wait since
	deferred  map[*ssa.Defer]bool // whether it is certain
}

func newState() *state {
	return &state{map[ssa.Value]refs{}, map[place]content{}, map[*object]release{}, map[*object]truncation{}, map[*object]step{}, map[*ssa.Defer]bool{}}
}

func (s *state) clone() *state {
	return &state{maps.Clone(s.regs), maps.Clone(s.mem), maps.Clone(s.released), maps.Clone(s.truncated), maps.Clone(s.shared), maps.Clone(s.deferred)}
}

// paths keeps the ways to one block apart by what they gave back. A program
// that puts a value back and then takes another one is not to be mixed up with
// the way around both.
type paths map[string]*state

const maxPaths = 8

// add reports whether anything changed.
func (p paths) add(s *state, a *analyser) bool {
	if have := p["*"]; have != nil {
		return have.join(s, a)
	}
	key := s.given()
	if have := p[key]; have != nil {
		return have.join(s, a)
	}
	p[key] = s
	if len(p) <= maxPaths {
		return true
	}
	delete(p, key)
	all := []*state{s}
	for _, k := range slices.Sorted(maps.Keys(p)) {
		all = append(all, p[k])
		delete(p, k)
	}
	s = merge(all, a)
	p["*"] = s
	return true
}

// states returns copies of the states, always in the same order.
func (p paths) states() []*state {
	var out []*state
	for _, k := range slices.Sorted(maps.Keys(p)) {
		out = append(out, p[k].clone())
	}
	return out
}

// merge joins ways that differ in what they gave back. One that puts a value
// back often also clears the place that held it. Joined, the place would seem to
// hold what may be back in the pool, so there it is replaced by an unknown value.
func merge(all []*state, a *analyser) *state {
	type hold struct {
		p place
		o *object
	}
	released := map[*object]bool{}
	for _, s := range all {
		for o := range s.released {
			released[o] = true
		}
	}
	cleared := map[hold]bool{}
	for _, t := range all {
		for p, c := range t.mem {
			for x := range c.refs {
				h := hold{p, x.obj}
				if _, done := cleared[h]; done || !released[x.obj] {
					continue
				}
				cleared[h] = !slices.ContainsFunc(all, func(u *state) bool {
					d, known := u.mem[p]
					_, back := u.released[x.obj]
					return back && (!known || d.refs.has(x.obj))
				})
			}
		}
	}
	out := all[0].clone()
	for _, s := range all[1:] {
		out.join(s, a)
	}
	for h, safe := range cleared {
		if !safe {
			continue
		}
		c, kept := out.mem[h.p], refs{}
		for x := range c.refs {
			if x.obj != h.o {
				kept[x] = true
			}
		}
		kept[ref{obj: a.intern(object{kind: unknown, site: h.p})}] = true
		c.refs = kept
		out.mem[h.p] = c
	}
	return out
}

// given names the objects that are in a pool again.
func (s *state) given() string {
	var out []string
	for o := range s.released {
		out = append(out, strconv.Itoa(o.id))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// join adds what holds in t to s, and reports whether s changed.
func (s *state) join(t *state, a *analyser) bool {
	changed := false
	for v, r := range t.regs {
		if u := union(s.regs[v], r); len(u) != len(s.regs[v]) {
			s.regs[v], changed = u, true
		}
	}
	first := func(p place, buffer bool) refs {
		if p.obj.kind == fresh || p.obj.kind == closure {
			return nil // was zero
		}
		return refs{ref{obj: a.loadedFrom(p, nil, buffer)}: true}
	}
	for p, c := range t.mem {
		d, ok := s.mem[p]
		if !ok {
			d = content{refs: first(p, c.buffer)}
		}
		u := union(d.refs, c.refs)
		n := content{u, d.written, d.buffer || c.buffer}
		if n.written == nil {
			n.written = c.written
		}
		if !ok || len(u) != len(d.refs) || n.buffer != d.buffer || n.written != d.written {
			s.mem[p], changed = n, true
		}
	}
	for p, c := range s.mem {
		if _, ok := t.mem[p]; !ok {
			if u := union(c.refs, first(p, c.buffer)); len(u) != len(c.refs) {
				c.refs = u
				s.mem[p], changed = c, true
			}
		}
	}
	for o, r := range t.released {
		have, ok := s.released[o]
		if !ok {
			r.must = false
			s.released[o], changed = r, true
			continue
		}
		n := have
		n.must = have.must && r.must
		n.group = maps.Clone(have.group)
		maps.Copy(n.group, r.group)
		n.gens = maps.Clone(have.gens)
		maps.Copy(n.gens, r.gens)
		if n.value != r.value {
			n.value = nil
		}
		if n.must != have.must || n.value != have.value || len(n.group) != len(have.group) || len(n.gens) != len(have.gens) {
			s.released[o], changed = n, true
		}
	}
	for o, r := range s.released {
		if _, ok := t.released[o]; !ok && r.must {
			r.must = false
			s.released[o], changed = r, true
		}
	}
	for o, r := range t.truncated {
		have, ok := s.truncated[o]
		n := have
		if !ok {
			n = r
			n.must = false
		} else {
			n.must, n.dirty = have.must && r.must, have.dirty || r.dirty
		}
		if !ok || n.must != have.must || n.dirty != have.dirty {
			s.truncated[o], changed = n, true
		}
	}
	for o, r := range s.truncated {
		if _, ok := t.truncated[o]; !ok && r.must {
			r.must = false
			s.truncated[o], changed = r, true
		}
	}
	for o, e := range t.shared {
		if _, ok := s.shared[o]; !ok {
			s.shared[o], changed = e, true
		}
	}
	for d, must := range t.deferred {
		have, ok := s.deferred[d]
		if n := ok && have && must; !ok || n != have {
			s.deferred[d], changed = n, true
		}
	}
	for d, must := range s.deferred {
		if _, ok := t.deferred[d]; !ok && must {
			s.deferred[d], changed = false, true
		}
	}
	return changed
}

// rewrite replaces every ref in s that f changes.
func (s *state) rewrite(f func(ref) ref) {
	apply := func(r refs) refs {
		var out refs
		for x := range r {
			if y := f(x); y != x {
				if out == nil {
					out = maps.Clone(r)
				}
				delete(out, x)
			}
		}
		if out == nil {
			return r
		}
		for x := range r {
			out[f(x)] = true
		}
		return out
	}
	for v, r := range s.regs {
		s.regs[v] = apply(r)
	}
	for p, c := range s.mem {
		c.refs = apply(c.refs)
		s.mem[p] = c
	}
}

// remade is called when an instruction in a loop makes objects again. What it
// made before gets another name, so that the two are not taken for one.
func (s *state) remade(a *analyser, objs map[*object]bool) {
	again := func(x *object) bool {
		for ; x.kind == loaded; x = x.parent {
			if objs[x] {
				return true
			}
		}
		return objs[x]
	}
	seen, present := false, s.objects()
	for x := range present {
		if again(x) {
			seen = true
			break
		}
	}
	if !seen {
		return
	}
	var rename func(x *object) *object
	rename = func(x *object) *object {
		switch {
		case objs[x]:
			y := *x
			y.old, y.id = true, 0
			return a.intern(y)
		case x.kind == loaded && again(x):
			return a.loadedFrom(place{rename(x.parent), x.path}, nil, x.buffer)
		}
		return x
	}
	s.rewrite(func(r ref) ref { r.obj = rename(r.obj); return r })
	for p, c := range s.mem {
		if q := rename(p.obj); q != p.obj {
			delete(s.mem, p)
			to := place{q, p.path}
			if d, ok := s.mem[to]; ok {
				c.refs = union(d.refs, c.refs)
			}
			s.mem[to] = c
		}
	}
	// The earlier ones share a name. If only some are in the pool, the name says
	// nothing any more.
	var mixed []*object
	for x := range present {
		if y := rename(x); y != x && present[y] {
			_, a := s.released[x]
			_, b := s.released[y]
			if a != b {
				mixed = append(mixed, y)
			}
		}
	}
	for x, r := range s.released {
		group := map[*object]bool{}
		for g := range r.group {
			group[rename(g)] = true
		}
		r.group = group
		if y := rename(x); y != x {
			delete(s.released, x)
			r.must = false // an earlier one may have been missed
			s.released[y] = r
		} else {
			s.released[x] = r
		}
	}
	for _, y := range mixed {
		delete(s.released, y)
	}
	for x, t := range s.truncated {
		if y := rename(x); y != x {
			delete(s.truncated, x)
			t.must = false
			s.truncated[y] = t
		}
	}
	for x, e := range s.shared {
		if y := rename(x); y != x {
			delete(s.shared, x)
			s.shared[y] = e
		}
	}
}

func (s *state) objects() map[*object]bool {
	out := map[*object]bool{}
	for _, r := range s.regs {
		for x := range r {
			out[x.obj] = true
		}
	}
	for p, c := range s.mem {
		out[p.obj] = true
		for x := range c.refs {
			out[x.obj] = true
		}
	}
	for o := range s.released {
		out[o] = true
	}
	return out
}
