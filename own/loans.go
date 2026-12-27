package own

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/own/flow"
	"github.com/anicoll/alloy/types"
)

// A loan is one borrow: the Ref or Window statement that made it, or, with
// param >= 0, whatever a parameter already borrowed when the function began.
type loan struct {
	place mir.Place
	mut   bool
	past  bool // of what is behind the references in place
	pos   ast.Pos
	param int         // origin loan of this parameter, else -1
	inner bool        // with param: what the parameter's referent borrows, not the referent
	temp  mir.LocalID // two-phase: the temp that only feeds one call, else 0
	view  *types.Type // the interface a value is lent as: a borrow of a hidden slot of this frame, not of place
}

type borrows struct {
	*checker
	loans  []loan
	site   map[*mir.Assign]int
	relent map[*mir.Operand]int // loans made by copying a &func of a changer
	holds  []bool               // locals that can carry loans
	env    []bool               // raw pointers that turn back into something checked (trackRaw)
	window []bool               // values that are or have a mutable window of a list
	method map[mir.LocalID]bool // methods taken from an interface value
	loose  []bool               // windows of which it isn't known what is the list, and what is with them
	sticky []bool               // Hold holders: assignment never clears them
	in     map[*mir.Block]*lstate
	// finding: this is findLent at work, found that it added something.
	finding, found bool
	why            map[int]string // per loan: a note for errors about it
	keeper         int            // the parameter that keeps the loan being checked, else 0
}

// lstate maps each local to the set of loans it carries.
// at holds, for a local of reference type, the part of of that says where the
// reference itself points; the rest is what the values there borrow. nil: all.
// For a window it holds the loans of the list that it is of.
// After the locals, of has what the referent of each parameter borrows: at first
// the parameter's own loan, then also what was stored there (beyond).
type lstate struct{ of, at []flow.Bits }

func (s *lstate) clone() *lstate {
	k, n := len(s.of), 0
	for i, b := range s.of {
		n += len(b) + len(s.at[i])
	}
	sets, words := make([]flow.Bits, 2*k), make(flow.Bits, 0, n) // one allocation for all
	copied := func(b flow.Bits) flow.Bits {
		if b == nil {
			return nil
		}
		from := len(words)
		words = append(words, b...)
		return words[from:len(words):len(words)]
	}
	c := &lstate{of: sets[:k:k], at: sets[k:]}
	for i := range s.of {
		c.of[i], c.at[i] = copied(s.of[i]), copied(s.at[i])
	}
	return c
}

func (s *lstate) merge(o *lstate) bool {
	grew := false
	for i, b := range o.of {
		if b != nil && s.of[i].Or(b) {
			grew = true
		}
		if o.at[i] != nil && s.at[i].Or(o.at[i]) {
			grew = true
		}
	}
	return grew
}

func newBorrows(c *checker) *borrows {
	f := c.f
	b := &borrows{checker: c, method: map[mir.LocalID]bool{}, site: map[*mir.Assign]int{}, relent: map[*mir.Operand]int{},
		holds: make([]bool, len(f.Locals)), env: make([]bool, len(f.Locals)), window: make([]bool, len(f.Locals)), loose: make([]bool, len(f.Locals)), sticky: make([]bool, len(f.Locals)),
		in: map[*mir.Block]*lstate{}, why: map[int]string{}}
	for i, l := range f.Locals {
		b.holds[i] = l.Type.HoldsBorrow()
	}
	b.trackRaw()
	for i, l := range f.Locals {
		b.window[i] = b.window[i] || l.Type.Kind != types.Ref && lendsOn(l.Type, false)
	}
	b.findLoose()
	for i := 1; i <= f.NParams; i++ {
		if b.holds[i] && !ownsFuncs(f.Locals[i].Type) {
			b.loans = append(b.loans, loan{place: mir.L(mir.LocalID(i)), param: i, pos: f.Locals[i].Pos})
			if t := f.Locals[i].Type; t.Kind == types.Ref && hasRef(t.Elem) {
				b.loans = append(b.loans, loan{place: mir.L(mir.LocalID(i)), param: i, inner: true, pos: f.Locals[i].Pos})
			}
		}
	}
	other := otherUses(c.g, len(f.Locals))
	for _, bl := range c.g.Order {
		for _, s := range bl.Stmts {
			b.relend(s)
			switch s := s.(type) {
			case *mir.Hold:
				b.holds[s.Holder] = true
				b.sticky[s.Holder] = true
			case *mir.Call:
				if lends(s) {
					b.holds[s.Dst.Local] = true
				}
			case *mir.Assign:
				var l loan
				switch r := s.X.(type) {
				case *mir.Ref:
					l = loan{place: r.Place, mut: r.Mut}
				case *mir.Window:
					l = loan{place: r.Place, mut: r.Mut}
				case *mir.Intrinsic:
					if r.Op == hir.IfaceMethod {
						b.method[s.Dst.Local] = true
					}
					if r.Op != hir.IfaceRef && r.Op != hir.IfaceRecast {
						continue
					}
					b.site[s] = len(b.loans)
					b.loans = append(b.loans, loan{place: mir.L(0), pos: s.Pos, param: -1, view: r.Type.Elem})
					continue
				default:
					continue
				}
				l.pos, l.param = s.Pos, -1
				if t := f.PlaceType(l.place); carriesFunc(t) && c.changer(l.place) {
					l.mut = true
				}
				d := s.Dst.Local
				if l.mut && len(s.Dst.Proj) == 0 && d != 0 && f.Locals[d].Name == "" && !other[d] {
					l.temp = d
				}
				b.site[s] = len(b.loans)
				b.loans = append(b.loans, l)
			}
		}
	}
	return b
}

func (c *checker) changer(p mir.Place) bool { return c.changes != nil && c.changes[p.Local] }

// relend makes a loan for each copy s makes of a borrow of a changer.
func (b *borrows) relend(s mir.Stmt) {
	if b.changes == nil {
		return
	}
	flow.Stmt(s, func(p mir.Place, a flow.Acc, o *mir.Operand) {
		if a != flow.Read || o == nil || !b.changer(p) {
			return
		}
		if t := b.f.PlaceType(p); carriesFunc(t) && hasRef(t) {
			b.relent[o] = len(b.loans)
			b.loans = append(b.loans, loan{place: p, past: true, mut: true, pos: flow.Pos(s), param: -1})
		}
	})
}

// otherUses marks the locals that are used for anything but a direct call
// argument.
func otherUses(g *flow.Graph, n int) []bool {
	other := make([]bool, n)
	use := func(p mir.Place, a flow.Acc, _ *mir.Operand) {
		if a != flow.Write && a != flow.Dead && a != flow.Drop || a == flow.Write && len(p.Proj) > 0 {
			other[p.Local] = true
		}
	}
	for _, b := range g.Order {
		for _, s := range b.Stmts {
			switch s := s.(type) {
			case *mir.Call:
				if s.Ptr != nil {
					flow.Operand(s.Ptr, use)
				}
				for i := range s.Args {
					if a := &s.Args[i]; a.Kind == mir.OpConst || len(a.Place.Proj) > 0 {
						flow.Operand(a, use)
					}
				}
				if len(s.Dst.Proj) > 0 {
					other[s.Dst.Local] = true
				}
			case *mir.Hold:
				for _, a := range s.Args {
					if a.Kind != mir.OpConst {
						other[a.Place.Local] = true
					}
				}
			case *mir.Keep:
				other[s.Local] = true
			default:
				flow.Stmt(s, use)
			}
		}
		flow.Term(b.Term, use)
	}
	return other
}

// trackRaw makes raw pointers carry loans where they can turn back into
// something checked: a func value's environment, and a closure's captures.
func (b *borrows) trackRaw() {
	for i, l := range b.f.Locals {
		if l.Type.Kind == types.RawPtr && (ownsFuncs(l.Type.Elem) || refPointee(l.Type)) {
			b.holds[i] = true
		}
	}
	raw := func(id mir.LocalID) bool { return b.f.Locals[id].Type.Kind == types.RawPtr }
	mark := func(o mir.Operand) bool {
		if o.Kind != mir.OpConst && raw(o.Place.Local) && !b.env[o.Place.Local] {
			b.holds[o.Place.Local], b.env[o.Place.Local] = true, true
			return true
		}
		return false
	}
	if b.f.IsClosure && b.f.NParams > 0 {
		b.holds[b.f.NParams], b.env[b.f.NParams] = true, true
	}
	for changed := true; changed; {
		changed = false
		for _, bl := range b.g.Order {
			for _, s := range bl.Stmts {
				a, ok := s.(*mir.Assign)
				if !ok {
					continue
				}
				if fv, ok := a.X.(*mir.FuncVal); ok && mark(fv.Env) {
					changed = true
				}
				// The header of a mutable window (check's mutWindow): a list that
				// doesn't own its storage borrows what the pointer came from.
				if in, ok := a.X.(*mir.Intrinsic); ok && windowHeader(in) && len(a.Dst.Proj) == 0 {
					b.window[a.Dst.Local] = true
					changed = mark(in.Args[0]) || changed
					if !b.holds[a.Dst.Local] {
						b.holds[a.Dst.Local] = true
						changed = true
					}
				}
				// Backwards from an environment pointer to what fed it.
				if len(a.Dst.Proj) == 0 && b.env[a.Dst.Local] {
					switch r := a.X.(type) {
					case *mir.Use:
						changed = mark(r.X) || changed
					case *mir.Cast:
						changed = mark(r.X) || changed
					}
				}
				// Forwards from the closure's environment into local copies.
				if b.f.IsClosure && len(a.Dst.Proj) == 0 && raw(a.Dst.Local) && !b.env[a.Dst.Local] {
					var src mir.Operand
					switch r := a.X.(type) {
					case *mir.Use:
						src = r.X
					case *mir.Cast:
						src = r.X
					default:
						continue
					}
					if src.Kind != mir.OpConst && b.env[src.Place.Local] {
						b.holds[a.Dst.Local], b.env[a.Dst.Local] = true, true
						changed = true
					}
				}
			}
		}
	}
}

// findLoose finds the windows whose list isn't known: they come from a function
// of the program, or something else can be put in their place. All their loans
// count as those of the list and of its elements.
func (b *borrows) findLoose() {
	if !slices.Contains(b.window, true) {
		return
	}
	next := map[mir.LocalID]bool{} // only taken for next of chunks_mut
	for _, bl := range b.g.Order {
		for _, s := range bl.Stmts {
			if c, ok := s.(*mir.Call); ok && c.Detached && c.Args[0].Kind != mir.OpConst && len(c.Args[0].Place.Proj) == 0 {
				next[c.Args[0].Place.Local] = true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		mark := func(l mir.LocalID) {
			if b.window[l] {
				b.window[l], b.loose[l], changed = false, true, true
			}
		}
		for _, bl := range b.g.Order {
			for _, s := range bl.Stmts {
				switch s := s.(type) {
				case *mir.Assign:
					switch r := s.X.(type) {
					case *mir.Ref:
						if d := s.Dst.Local; r.Mut && lendsOn(b.f.PlaceType(r.Place), false) && !(next[d] && b.f.Locals[d].Name == "") {
							mark(r.Place.Local)
						}
					default:
						flow.RvalueOperands(r, func(o *mir.Operand) {
							if o.Kind != mir.OpConst && b.loose[o.Place.Local] {
								mark(s.Dst.Local)
							}
						})
					}
				case *mir.Call:
					if g := b.p.BySym[s.Sym]; s.Sym == "" || g == nil || g.Lends == nil || !g.Lends.Written {
						mark(s.Dst.Local)
						continue
					}
					for i := range s.Args {
						if o := &s.Args[i]; o.Kind != mir.OpConst && b.loose[o.Place.Local] {
							mark(s.Dst.Local)
						}
					}
				}
			}
		}
	}
}

// refPointee reports a raw pointer to something that holds references. replace
// and swap are lowered to loads and stores through such pointers, which have to
// move the borrows as an assignment would.
func refPointee(t *types.Type) bool {
	return t != nil && t.Kind == types.RawPtr && t.Elem != nil && hasRef(t.Elem)
}

// referent is the index in lstate.of of what parameter p refers to.
func (b *borrows) referent(p int) int { return len(b.f.Locals) + p - 1 }

// beyond returns the loans of what is in the referent of parameter p, nil if no
// borrow can be there.
func (b *borrows) beyond(s *lstate, p int) flow.Bits { return s.of[b.referent(p)] }

// loaded returns the loans in what the raw pointer in o points to: what the
// locals it may point into hold, or a parameter's own loan.
func (b *borrows) loaded(s *lstate, o *mir.Operand) flow.Bits {
	out := b.set()
	set := b.operand(s, o)
	if set == nil {
		return out
	}
	set.Each(func(i int) {
		l := &b.loans[i]
		if l.param >= 0 {
			if set := b.beyond(s, l.param); set != nil {
				or(out, set)
			} else {
				out.Set(i)
			}
			return
		}
		if t := b.f.Locals[l.place.Local].Type; t.Kind == types.Ref && s.at[l.place.Local] != nil && b.far(l) {
			or(out, b.within(s, l.place.Local))
			return
		}
		or(out, b.values(s, l.place))
	})
	return out
}

// directLoan returns the loan taken by the one statement that made the
// reference in o, when it borrows a local's own storage.
func (b *borrows) directLoan(o *mir.Operand) (int, bool) {
	if o.Kind == mir.OpConst || len(o.Place.Proj) > 0 {
		return 0, false
	}
	var def *mir.Assign
	n := 0
	for _, bl := range b.f.Blocks {
		for _, st := range bl.Stmts {
			if a, ok := st.(*mir.Assign); ok && len(a.Dst.Proj) == 0 && a.Dst.Local == o.Place.Local {
				def, n = a, n+1
			}
		}
	}
	if n != 1 {
		return 0, false
	}
	if r, ok := def.X.(*mir.Ref); !ok || b.throughRef(r.Place, 0) {
		return 0, false
	}
	i, ok := b.site[def]
	return i, ok
}

// windowHeader reports list_from_raw(p, n, 0) with constant cap 0.
func windowHeader(in *mir.Intrinsic) bool {
	if in.Op != hir.ListFromRaw || len(in.Args) != 3 || in.Args[2].Kind != mir.OpConst {
		return false
	}
	n, ok := in.Args[2].Const.(int64)
	return ok && n == 0
}

func (b *borrows) set() flow.Bits { return flow.NewBits(len(b.loans)) }

func (b *borrows) entry() *lstate {
	n := len(b.f.Locals) + b.f.NParams
	s := &lstate{make([]flow.Bits, n), make([]flow.Bits, n)}
	for i, h := range b.holds {
		if h {
			s.of[i] = b.set()
			if b.f.Locals[i].Type.Kind == types.Ref || b.window[i] || b.env[i] {
				s.at[i] = b.set()
			}
		}
	}
	for i, l := range b.loans {
		if l.param >= 0 {
			s.of[l.param].Set(i)
			if s.at[l.param] != nil && !l.inner {
				s.at[l.param].Set(i)
			}
			if b.part(&l) == hir.Inside {
				s.of[b.referent(l.param)] = b.set()
				s.of[b.referent(l.param)].Set(i)
			}
		}
	}
	return s
}

// operand returns the loans the value of o carries (nil if none can).
func (b *borrows) operand(s *lstate, o *mir.Operand) flow.Bits {
	if o.Kind == mir.OpConst || !b.holds[o.Place.Local] {
		return nil
	}
	l := o.Place.Local
	if len(o.Place.Proj) > 0 {
		t := b.f.PlaceType(o.Place)
		// A part that cannot hold a borrow carries none. A closure reads its
		// captures out of a raw environment, so those keep the loans.
		if !t.HoldsBorrow() && !(t.Kind == types.RawPtr && b.f.IsClosure) {
			return nil
		}
	}
	if i, ok := b.relent[o]; ok {
		n := s.of[l].Clone()
		n.Set(i)
		return n
	}
	if t := b.f.PlaceType(o.Place); len(o.Place.Proj) > 0 && s.at[l] != nil && !b.env[l] && hasRef(t) && !lendsOn(t, false) {
		return b.within(s, l)
	}
	return s.of[l]
}

// within returns what the values that the reference r points to borrow,
// without the loans of those values themselves.
func (b *borrows) within(s *lstate, r mir.LocalID) flow.Bits {
	out := b.set()
	s.of[r].Each(func(i int) {
		if !s.at[r].Has(i) {
			out.Set(i)
		}
	})
	s.at[r].Each(func(i int) {
		l := &b.loans[i]
		switch {
		case l.param >= 0:
			or(out, b.beyond(s, l.param))
		case l.view != nil:
			out.Set(i)
		case !b.far(l):
			or(out, b.values(s, l.place))
		}
	})
	return out
}

// values returns what the local of p holds. For a place in a window that is what
// the elements borrow, without the list.
func (b *borrows) values(s *lstate, p mir.Place) flow.Bits {
	if b.window[p.Local] && !lendsOn(b.f.PlaceType(p), false) {
		return b.within(s, p.Local)
	}
	return s.of[p.Local]
}

// shared returns the index of the last projection of p that goes through a
// shared reference kept in a value (not in a local on its own), or -1. What is
// behind it stays put whatever happens to the place the reference was read from.
func (b *borrows) shared(p mir.Place) int {
	t, at := b.f.Locals[p.Local].Type, -1
	for i, j := range p.Proj {
		if j.Kind == mir.ProjDeref && t.Kind == types.Ref && !t.Mut {
			at = i
		}
		t = j.Type
	}
	return at
}

// points returns where the reference made by x points.
func (b *borrows) points(s *lstate, a *mir.Assign, v flow.Bits) flow.Bits {
	ref := func(p mir.Place) flow.Bits {
		if i := b.shared(p); i >= 0 && b.f.PlaceType(p).Kind != types.Func {
			if i == 0 && s.at[p.Local] != nil {
				return s.at[p.Local]
			}
			return v
		}
		out := b.set()
		if i, ok := b.site[a]; ok {
			out.Set(i)
		}
		t, n := b.f.Locals[p.Local].Type, 0
		for i, j := range p.Proj {
			if j.Kind == mir.ProjDeref && (t.Kind == types.Ref || t.Kind == types.RawPtr) {
				if i > 0 || t.Kind == types.RawPtr {
					return v
				}
				n++
			}
			t = j.Type
		}
		if n > 0 && s.at[p.Local] == nil {
			return v
		}
		if n > 0 || b.window[p.Local] && !lendsOn(b.f.PlaceType(p), false) {
			or(out, s.at[p.Local])
		}
		return out
	}
	from := func(o *mir.Operand) flow.Bits {
		if o.Kind == mir.OpConst || s.at[o.Place.Local] == nil {
			return v
		}
		if _, ok := b.relent[o]; ok {
			return v
		}
		if len(o.Place.Proj) == 0 || b.window[o.Place.Local] && lendsOn(b.f.PlaceType(o.Place), false) {
			return s.at[o.Place.Local]
		}
		return v
	}
	switch r := a.X.(type) {
	case *mir.Ref:
		return ref(r.Place)
	case *mir.Window:
		return ref(r.Place)
	case *mir.Use:
		return from(&r.X)
	case *mir.Cast:
		return from(&r.X)
	case *mir.Aggregate:
		if b.window[a.Dst.Local] {
			out := b.set()
			for i := range r.Elems {
				if o := &r.Elems[i]; o.Kind != mir.OpConst && b.window[o.Place.Local] && lendsOn(b.opType(o), false) {
					or(out, s.at[o.Place.Local])
				}
			}
			return out
		}
	case *mir.Intrinsic:
		if windowHeader(r) {
			return from(&r.Args[0])
		}
		if o := &r.Args; r.Op == hir.ListPtr && b.env[a.Dst.Local] {
			return b.lists(s, &(*o)[0], v)
		}
	}
	return v
}

// lists returns the loans of the lists that o is a window of, or refers to: for
// a reference to a window, those of the window's list. all: if that isn't known.
func (b *borrows) lists(s *lstate, o *mir.Operand, all flow.Bits) flow.Bits {
	if o.Kind == mir.OpConst || len(o.Place.Proj) > 0 || s.at[o.Place.Local] == nil {
		return all
	}
	at := s.at[o.Place.Local]
	if b.f.Locals[o.Place.Local].Type.Kind != types.Ref {
		return at
	}
	out := b.set()
	at.Each(func(i int) {
		l := &b.loans[i]
		switch local := l.param < 0 && l.view == nil && !b.far(l); {
		case local && b.window[l.place.Local]:
			or(out, s.at[l.place.Local])
		case local && b.loose[l.place.Local]:
			or(out, s.of[l.place.Local])
		default:
			out.Set(i)
		}
	})
	return out
}

func or(dst, src flow.Bits) {
	if src != nil {
		dst.Or(src)
	}
}

// value returns the loans carried by an rvalue.
func (b *borrows) value(s *lstate, a *mir.Assign) flow.Bits {
	out := b.set()
	switch r := a.X.(type) {
	case *mir.Ref:
		if b.reborrow(s, r.Place, out) {
			break
		}
		out.Set(b.site[a])
		or(out, s.of[r.Place.Local])
	case *mir.Window:
		if b.reborrow(s, r.Place, out) {
			break
		}
		out.Set(b.site[a])
		or(out, s.of[r.Place.Local])
	case *mir.Intrinsic:
		if i, ok := b.site[a]; ok {
			out.Set(i)
		}
		for i := range r.Args {
			o := &r.Args[i]
			if r.Op == hir.PtrLoad && refPointee(b.opType(o)) {
				or(out, b.loaded(s, o))
				continue
			}
			if r.Op == hir.PtrOfPlace && a.Dst.Local != 0 && refPointee(b.f.Locals[a.Dst.Local].Type) {
				// Only the place itself, not what it holds: a store
				// through the pointer changes nothing else.
				if i, ok := b.directLoan(o); ok {
					out.Set(i)
				} else {
					or(out, b.operand(s, o))
				}
				continue
			}
			// A func value read through a pointer: what it borrowed where it
			// was, not the place it was in.
			if r.Op == hir.PtrLoad && ownsFuncs(r.Type) {
				or(out, b.contents(s, o))
				continue
			}
			// A pointer to func values that stays raw: it matters what they
			// borrow, not where they are.
			if (r.Op == hir.ListPtr || r.Op == hir.PtrOfPlace) && b.holds[a.Dst.Local] && !b.env[a.Dst.Local] {
				or(out, b.contents(s, o))
				continue
			}
			// ptr_of keeps loans only for environment pointers (see trackRaw).
			if r.Op == hir.PtrOfPlace || r.Op == hir.ListPtr && b.holds[a.Dst.Local] || windowHeader(r) || r.Type != nil && r.Type.HoldsBorrow() {
				or(out, b.operand(s, o))
			}
		}
	case *mir.Discr, *mir.Len, *mir.Unary, *mir.Binary:
	default:
		flow.RvalueOperands(r, func(o *mir.Operand) { or(out, b.operand(s, o)) })
	}
	return out
}

// reborrow handles a borrow of something behind a shared reference that is
// stored in a value, such as p.src[n:]: it borrows what p.src does, not p.
func (b *borrows) reborrow(s *lstate, p mir.Place, out flow.Bits) bool {
	i := b.shared(p)
	if i < 0 || i == 0 && !b.holds[p.Local] || b.f.PlaceType(p).Kind == types.Func {
		return false
	}
	or(out, b.operand(s, &mir.Operand{Kind: mir.OpCopy, Place: mir.Place{Local: p.Local, Proj: p.Proj[:i]}}))
	return true
}

// kill forgets the loans of places reached through the reference in l, which
// is about to point somewhere else. The loans on what it pointed to stay.
func (b *borrows) kill(s *lstate, l mir.LocalID, in flow.Bits) {
	for i := range b.loans {
		if b.loans[i].param < 0 && b.loans[i].place.Local == l && b.far(&b.loans[i]) {
			for j, set := range s.of {
				if set != nil {
					set.Clear(i)
				}
				if s.at[j] != nil {
					s.at[j].Clear(i)
				}
			}
			if in != nil {
				in.Clear(i)
			}
		}
	}
}

// throughRef reports whether p dereferences a reference or raw pointer at or
// after projection n.
func (b *borrows) throughRef(p mir.Place, n int) bool {
	t := b.f.Locals[p.Local].Type
	for i, j := range p.Proj {
		if i >= n && j.Kind == mir.ProjDeref && (t.Kind == types.Ref || t.Kind == types.RawPtr) {
			return true
		}
		t = j.Type
	}
	return false
}

// far reports a loan of something that isn't in the local that its place starts
// at, but behind a reference there.
func (b *borrows) far(l *loan) bool { return l.past || b.throughRef(l.place, 0) }

// derefs counts the references that p goes through.
func (b *borrows) derefs(p mir.Place) int {
	t, n := b.f.Locals[p.Local].Type, 0
	for _, j := range p.Proj {
		if j.Kind == mir.ProjDeref && t.Kind == types.Ref {
			n++
		}
		t = j.Type
	}
	return n
}

// store moves incoming loans into dst.
func (b *borrows) store(s *lstate, dst mir.Place, in, at flow.Bits, pos ast.Pos) {
	l := dst.Local
	if len(dst.Proj) == 0 {
		at = at.Clone()
		b.kill(s, l, in)
		if s.at[l] != nil {
			s.at[l] = b.set()
			at.Each(func(i int) {
				if in.Has(i) {
					s.at[l].Set(i)
				}
			})
		}
		if b.holds[l] {
			if b.sticky[l] {
				or(s.of[l], in)
			} else {
				s.of[l] = in.Clone()
			}
		}
		return
	}
	if b.window[l] && lendsOn(b.f.PlaceType(dst), false) {
		s.at[l].Or(at)
	}
	if in.Empty() {
		return
	}
	if b.throughRef(dst, 0) {
		b.storeThrough(s, l, deposit{in, pos, b.derefs(dst) > 1, lendsOn(b.f.PlaceType(dst), true)})
		return
	}
	if b.holds[l] {
		b.selfBorrow(l, in, pos)
		if on := b.lentOn(s, l, false); on != nil {
			b.reach(s, on, deposit{in: in, pos: pos}, map[mir.LocalID]bool{l: true})
		}
		s.of[l].Or(in)
	}
}

// selfBorrow refuses a value that borrows from itself: it could be moved, and
// the borrow would point to where it was.
func (b *borrows) selfBorrow(l mir.LocalID, in flow.Bits, pos ast.Pos) {
	if !hasRef(b.f.Locals[l].Type) || b.sticky[l] {
		return
	}
	in.Each(func(i int) {
		if k := &b.loans[i]; k.param < 0 && k.view == nil && k.place.Local == l && !b.far(k) {
			b.report(pos, fmt.Sprintf("%q can't hold a borrow of itself", placeName(b.f, mir.L(l))), "store a copy made with .clone(), or keep the two in separate variables")
		}
	})
}

// A deposit is something stored that borrows.
type deposit struct {
	in   flow.Bits // its loans
	pos  ast.Pos
	deep bool // it may go through a &mut that is in the place it is stored to
	muts bool // it has a &mut in it
}

// storeThrough handles writing borrows to whatever the reference in r points
// at. A parameter's target outlives the function, so nothing borrowed may go
// there; a local target takes the loans on.
func (b *borrows) storeThrough(s *lstate, r mir.LocalID, d deposit) {
	if !b.holds[r] {
		return // raw pointer in std code
	}
	b.reach(s, b.targets(s, r), d, map[mir.LocalID]bool{})
	s.of[r].Or(d.in)
}

// targets returns the loans of what a store through the local r can change. The
// set of a &mut can have shared loans in it: of what is in the value it refers
// to.
func (b *borrows) targets(s *lstate, r mir.LocalID) flow.Bits {
	at, t := s.at[r], b.f.Locals[r].Type
	if at == nil {
		at = s.of[r]
	}
	if t.Kind == types.RawPtr {
		return s.of[r]
	}
	if t.Kind == types.Ref && !t.Mut {
		return at
	}
	out := b.set()
	at.Each(func(i int) {
		l := &b.loans[i]
		if pt := b.f.Locals[l.place.Local].Type; l.param < 0 && !l.mut && l.view == nil ||
			l.param >= 0 && pt.Kind == types.Ref && !pt.Mut && !mixes(pt) {
			return
		}
		out.Set(i)
	})
	if out.Empty() {
		return at
	}
	return out
}

// reach stores in into the places that the loans of a reference stand for, and
// into the lists that a window among them is of. With deep, the store may also
// go through a &mut kept in such a place.
func (b *borrows) reach(s *lstate, loans flow.Bits, d deposit, seen map[mir.LocalID]bool) {
	external := -1
	var roots []mir.LocalID
	var behind []flow.Bits // of a &mut stored behind a parameter
	loans.Each(func(i int) {
		if p := b.loans[i].param; p >= 0 {
			if b.handsOver(p, d.in) {
				set := b.beyond(s, p)
				if set == nil || seen[-mir.LocalID(p)] {
					return
				}
				seen[-mir.LocalID(p)] = true
				t := b.f.Locals[p].Type
				if t.Kind == types.Ref {
					t = t.Elem
				}
				if lendsOn(t, d.deep) {
					behind = append(behind, b.writable(set))
				}
				set.Or(d.in)
				s.of[p].Or(d.in)
				return
			}
			external = p
		} else if t := b.loans[i].place.Local; b.loans[i].view == nil && b.holds[t] && !seen[t] {
			seen[t] = true
			roots = append(roots, t)
		}
	})
	if external >= 0 {
		what := fmt.Sprintf("through %q", b.f.Locals[external].Name)
		if b.f.IsClosure && external == b.f.NParams {
			what = "into a captured variable"
		}
		b.report(d.pos, "cannot store a borrowed value "+what+", which outlives this function",
			"store a copy instead, using .clone()")
		return
	}
	for _, t := range roots {
		b.selfBorrow(t, d.in, d.pos)
		on := b.lentOn(s, t, d.deep)
		s.of[t].Or(d.in)
		switch {
		case on == nil:
		case b.window[t] || b.loose[t]:
			b.reach(s, on, d, seen)
		default:
			b.through(s, on, d, seen)
		}
	}
	for _, on := range behind {
		b.through(s, on, d, seen)
	}
}

// through stores what d has through each &mut that the loans in on are of. If
// there are some of the same in d, their own loans are no part of what is stored.
func (b *borrows) through(s *lstate, on flow.Bits, d deposit, seen map[mir.LocalID]bool) {
	on.Clone().Each(func(i int) {
		e := d
		if d.muts {
			e.in = d.in.Clone()
			chain := b.chain(s, i)
			d.in.Each(func(j int) {
				if chain.Has(j) || b.chain(s, j).Has(i) {
					e.in.Clear(j)
				}
			})
		}
		if !e.in.Empty() {
			one := b.set()
			one.Set(i)
			b.reach(s, one, e, maps.Clone(seen))
		}
	})
}

// chain returns loan i and, if it goes through a reference, the loans that make
// up that one.
func (b *borrows) chain(s *lstate, i int) flow.Bits {
	out := b.set()
	var walk func(i int)
	walk = func(i int) {
		if out.Has(i) {
			return
		}
		out.Set(i)
		l := &b.loans[i]
		if at := s.at[l.place.Local]; at != nil && l.param < 0 && b.far(l) {
			at.Each(walk)
		}
	}
	walk(i)
	return out
}

// lentOn returns the loans that a store into the local l goes on to: those of
// the list that l is a window of, and with deep of what a &mut in l refers to.
func (b *borrows) lentOn(s *lstate, l mir.LocalID, deep bool) flow.Bits {
	t := b.f.Locals[l].Type
	switch {
	case t.Kind == types.Ref:
	case b.window[l]:
		return b.writable(s.at[l])
	case b.loose[l]:
		return b.writable(s.of[l])
	case lendsOn(t, deep):
		return b.writable(s.of[l])
	}
	return nil
}

// writable returns those of the loans in set that something can be stored
// through: exclusive ones, and those of parameters that can be changed.
func (b *borrows) writable(set flow.Bits) flow.Bits {
	out := b.set()
	set.Each(func(i int) {
		k := &b.loans[i]
		if k.param < 0 && k.mut {
			out.Set(i)
		}
		if k.param >= 0 {
			switch pt := b.f.Locals[k.param].Type; {
			case pt.Kind != types.Ref && lendsOn(pt, true), k.inner && lendsOn(pt.Elem, true), !k.inner && pt.Kind == types.Ref && pt.Mut:
				out.Set(i)
			}
		}
	})
	return out
}

// lendsOn reports whether t has a window in it of a list that can hold borrows
// or, with deep, a &mut to something that can.
func lendsOn(t *types.Type, deep bool) bool {
	any := func(ts []*types.Type) bool {
		return slices.ContainsFunc(ts, func(t *types.Type) bool { return lendsOn(t, deep) })
	}
	switch t.Kind {
	case types.Ref:
		return deep && t.Mut && t.Elem.HoldsBorrow()
	case types.Array, types.List, types.Box:
		return lendsOn(t.Elem, deep)
	case types.Tuple:
		return any(t.Elems)
	case types.Struct, types.Enum:
		return windowType(t) && t.Named.Args[0].HoldsBorrow() || any(t.Named.Args)
	}
	return false
}

// windowType reports the type of a window of a list, or of chunks_mut.
func windowType(t *types.Type) bool {
	return strings.HasPrefix(t.Named.Name, "__Window[") || strings.HasPrefix(t.Named.Name, "__Chunks[")
}

// closure returns the func value that c calls, nil for a function or a method of
// an interface value.
func (b *borrows) closure(c *mir.Call) *mir.Operand {
	if c.Ptr == nil || c.Ptr.Kind == mir.OpConst || b.method[c.Ptr.Place.Local] {
		return nil
	}
	return c.Ptr
}

// stores handles a call or task with these operands: it may store what one of
// them borrows into what another one points to.
func (b *borrows) stores(s *lstate, to *mir.Func, closure *mir.Operand, ops []*mir.Operand, pos ast.Pos) {
	for i, o := range ops {
		t := b.opType(o)
		if t == nil || o.Kind == mir.OpConst {
			continue
		}
		funcs := false
		switch {
		case t.Kind != types.Ref:
			if !lendsOn(t, true) {
				continue
			}
		case !t.Elem.HoldsBorrow() || !(t.Mut || changesShared(t.Elem)):
			continue
		case ownsFuncs(t.Elem):
			if storage(t.Elem) {
				continue // never holds a func value that borrows
			}
			funcs = true
		}
		for j, q := range ops {
			d := deposit{pos: pos, deep: true}
			switch {
			case j == i, q == closure:
				continue // no closure stores what it captured (handsOver)
			case funcs:
				d.in = b.contents(s, q)
			case to != nil:
				d.in = b.lent(s, q, to.Lends.Store[i][j])
			default:
				d.in = b.operand(s, q)
			}
			if d.in != nil && !d.in.Empty() {
				qt := b.opType(q)
				d.muts = qt != nil && lendsOn(qt, true)
				d.in = d.in.Clone()
				b.storeThrough(s, o.Place.Local, d)
			}
		}
	}
}

// apply is the transfer function of one statement.
func (b *borrows) apply(s *lstate, st mir.Stmt) {
	switch st := st.(type) {
	case *mir.Assign:
		// A value written through a raw pointer that may become an environment.
		if in, ok := st.X.(*mir.Intrinsic); ok && in.Op == hir.PtrStore && len(in.Args) == 2 {
			b.keeps(s, &in.Args[1], st.Pos)
			if a := in.Args[0]; a.Kind != mir.OpConst && refPointee(b.opType(&in.Args[0])) {
				if v := b.operand(s, &in.Args[1]); v != nil && !v.Empty() {
					b.storeThrough(s, a.Place.Local, deposit{in: v.Clone(), pos: st.Pos})
				}
			}
			if a := in.Args[0]; a.Kind != mir.OpConst && b.holds[a.Place.Local] {
				or(s.of[a.Place.Local], b.operand(s, &in.Args[1]))
			}
		}
		// Zeroing a task scope or defer list starts it afresh.
		if u, ok := st.X.(*mir.Use); ok && u.X.Kind == mir.OpConst && len(st.Dst.Proj) == 0 && b.sticky[st.Dst.Local] {
			s.of[st.Dst.Local] = b.set()
		}
		// A Task holds only a raw pointer, so a borrow in its result could not
		// be followed.
		if g, ok := st.X.(*mir.Aggregate); ok && g.Type.Kind == types.Struct && hasRef(g.Type) &&
			len(g.Elems) == 1 && b.opType(&g.Elems[0]).Kind == types.RawPtr {
			b.report(st.Pos, "a task cannot return a borrowed value", "return a copy made with .clone()")
		}
		if g, ok := st.X.(*mir.Aggregate); ok && storage(g.Type) {
			for i := range g.Elems {
				b.keeps(s, &g.Elems[i], st.Pos)
			}
		}
		if u, ok := st.X.(*mir.Use); ok && b.intoStorage(st.Dst) {
			b.keeps(s, &u.X, st.Pos)
		}
		v := b.value(s, st)
		switch st.X.(type) {
		case *mir.Use, *mir.Aggregate:
			if len(st.Dst.Proj) == 0 {
				b.selfBorrow(st.Dst.Local, v, st.Pos)
			}
		}
		b.store(s, st.Dst, v, b.points(s, st, v), st.Pos)
	case *mir.Call:
		for i := range st.Args {
			b.keeps(s, &st.Args[i], st.Pos)
		}
		ops := callOperands(st)
		all := b.set()
		to := b.callee(st)
		for i, o := range ops {
			if to == nil {
				or(all, b.operand(s, o))
				continue
			}
			or(all, b.lent(s, o, to.Lends.Result[i]))
			if to.Lends.Result[i]&hir.Itself != 0 {
				b.explain(s, to, i, o)
			}
		}
		b.stores(s, to, b.closure(st), ops, st.Pos)
		if t := b.f.PlaceType(st.Dst); t.HoldsBorrow() || len(st.Dst.Proj) == 0 && b.holds[st.Dst.Local] {
			if !hasRef(t) && t.Kind != types.RawPtr {
				// Only closures in the result. A function cannot return one
				// that borrows its arguments, only hand back one passed in.
				all = b.set()
				for i := range st.Args {
					o := &st.Args[i]
					switch ot := b.opType(o); {
					case ot == nil || !ot.HoldsBorrow():
					case ot.Kind != types.Ref:
						or(all, b.operand(s, o))
					case ot.Mut: // replace and the like hand back what was there
						or(all, b.contents(s, o))
					}
				}
			}
			if st.Detached {
				all = b.carried(s, ops[0])
			}
			if lends(st) {
				all = b.set()
				or(all, b.operand(s, ops[0]))
			}
			at := all
			if len(st.Dst.Proj) == 0 && b.window[st.Dst.Local] {
				at = b.set()
				for _, o := range ops {
					if ot := b.opType(o); ot != nil && o.Kind != mir.OpConst && b.holds[o.Place.Local] && (lendsOn(ot, false) || ot.Kind == types.Ref && ot.Mut) {
						or(at, b.lists(s, o, b.operand(s, o)))
					}
				}
			}
			b.store(s, st.Dst, all, at, st.Pos)
		}
	case *mir.Hold:
		for i := range st.Args {
			or(s.of[st.Holder], b.operand(s, &st.Args[i]))
		}
		b.stores(s, nil, nil, operands(st.Args), st.Pos)
	case *mir.StorageDead:
		b.drop(s, st.Local)
	case *mir.Forget:
		b.drop(s, st.Local)
	}
}

// inside returns the loans of what o refers to, or of o itself if it is no
// reference.
func (b *borrows) inside(s *lstate, o *mir.Operand) flow.Bits {
	if o.Kind != mir.OpConst && len(o.Place.Proj) == 0 && s.at[o.Place.Local] != nil && b.f.Locals[o.Place.Local].Type.Kind == types.Ref {
		return b.within(s, o.Place.Local)
	}
	return b.operand(s, o)
}

// carried returns the loans that the local o refers to holds, without the loan
// on that local.
func (b *borrows) carried(s *lstate, o *mir.Operand) flow.Bits {
	out := b.set()
	if set := b.operand(s, o); set != nil {
		set.Each(func(i int) {
			l := &b.loans[i]
			if l.param >= 0 || l.view != nil || b.far(l) {
				out.Set(i)
			} else {
				or(out, s.of[l.place.Local])
			}
		})
	}
	return out
}

func (b *borrows) drop(s *lstate, l mir.LocalID) {
	b.kill(s, l, nil)
	if b.holds[l] {
		s.of[l] = b.set()
	}
}

// changesShared reports a type that can be given a new value through a shared
// borrow: channels and the like. A view and a map can't.
func changesShared(t *types.Type) bool {
	return t.Kind == types.Struct && !t.Named.View && !strings.HasPrefix(t.Named.Name, "Map[")
}

// hasRef reports whether a value of t can contain a reference outside of a
// func value.
func hasRef(t *types.Type) bool {
	switch t.Kind {
	case types.Ref:
		return true
	case types.Array, types.List, types.Box:
		return hasRef(t.Elem)
	case types.Tuple:
		for _, e := range t.Elems {
			if hasRef(e) {
				return true
			}
		}
	case types.Struct, types.Enum:
		if t.Named.View {
			return true
		}
		for _, a := range t.Named.Args {
			if hasRef(a) {
				return true
			}
		}
	}
	return false
}

func callOperands(c *mir.Call) []*mir.Operand {
	ops := make([]*mir.Operand, 0, len(c.Args)+1)
	if c.Ptr != nil {
		ops = append(ops, c.Ptr)
	}
	return append(ops, operands(c.Args)...)
}

func operands(args []mir.Operand) []*mir.Operand {
	ops := make([]*mir.Operand, len(args))
	for i := range args {
		ops[i] = &args[i]
	}
	return ops
}

func (b *borrows) opType(o *mir.Operand) *types.Type {
	if o.Type != nil {
		return o.Type
	}
	if o.Kind != mir.OpConst {
		return b.f.PlaceType(o.Place)
	}
	return nil
}

func (b *borrows) solve() {
	b.in[b.g.Order[0]] = b.entry()
	real := b.checker
	b.checker = &checker{p: b.p, f: b.f, g: b.g, d: discard(), seen: map[string]bool{}}
	for changed := true; changed; {
		changed = false
		for _, bl := range b.g.Order {
			in := b.in[bl]
			if in == nil {
				continue
			}
			s := in.clone()
			for _, st := range bl.Stmts {
				b.apply(s, st)
			}
			for _, n := range mir.Succs(bl.Term) {
				if t := b.in[n]; t == nil {
					b.in[n] = s.clone()
					changed = true
				} else if t.merge(s) {
					changed = true
				}
			}
		}
	}
	b.checker = real
}
