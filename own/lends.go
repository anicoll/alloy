package own

import (
	"fmt"

	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/own/flow"
	"github.com/anicoll/alloy/types"
)

// findLends works out what a call of each function of the program hands on:
// which arguments, or what they borrow, the result may borrow, and what may be
// stored through which mut parameter. It starts from nothing and looks at the
// callers of a function again when something was added, so recursion needs no
// special case.
//
// Library functions work through raw pointers that the checks don't follow, so
// their signatures decide (check). Closures are only called through func
// values, where nothing is known.
func findLends(p *mir.Program, ch *changers) {
	var queue []*mir.Func
	queued, callers := map[*mir.Func]bool{}, map[*mir.Func][]*mir.Func{}
	for _, f := range p.Funcs {
		if f.Lends != nil || f.Extern || len(f.Blocks) == 0 || f.IsClosure {
			continue
		}
		f.Lends = hir.NewLends(f.NParams)
		if !handsOn(f) {
			continue
		}
		queue, queued[f] = append(queue, f), true
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				if c, ok := s.(*mir.Call); ok && p.BySym[c.Sym] != nil {
					g := p.BySym[c.Sym]
					callers[g] = append(callers[g], f)
				}
			}
		}
	}
	for len(queue) > 0 {
		f := queue[0]
		queue, queued[f] = queue[1:], false
		if !findLent(p, f, ch.of[f]) {
			continue
		}
		for _, g := range callers[f] {
			if !queued[g] {
				queue, queued[g] = append(queue, g), true
			}
		}
	}
}

// handsOn reports a function whose types let it hand on a borrow at all.
func handsOn(f *mir.Func) bool {
	if hasRef(f.Locals[0].Type) {
		return true
	}
	for _, l := range f.Locals[1 : 1+f.NParams] {
		if t := l.Type; lendsOn(t, true) || t.Kind == types.Ref && hasRef(t.Elem) && changesShared(t.Elem) {
			return true
		}
	}
	return false
}

// findLent adds to f.Lends what the body of f hands on, going by what is known
// of the functions it calls. It reports whether anything was new.
func findLent(p *mir.Program, f *mir.Func, changes []bool) bool {
	c := &checker{p: p, f: f, g: flow.NewGraph(f), d: discard(), seen: map[string]bool{}, changes: changes}
	if len(c.g.Order) == 0 {
		return false
	}
	b := newBorrows(c)
	b.finding = true
	b.solve()
	for _, bl := range b.g.Order {
		if _, ok := bl.Term.(*mir.Return); !ok || b.in[bl] == nil || !b.holds[0] {
			continue
		}
		s, last := b.in[bl].clone(), f.Pos
		for _, st := range bl.Stmts {
			b.apply(s, st)
			if p := flow.Pos(st); p.Line != 0 {
				last = p
			}
		}
		s.of[0].Each(func(i int) {
			l := &b.loans[i]
			if l.param < 1 {
				return
			}
			b.find(&f.Lends.Result[l.param-1], b.part(l))
			if w := &f.Lends.Where[l.param-1]; b.part(l) == hir.Itself && w.Line == 0 {
				*w = last
			}
		})
	}
	return b.found
}

func (b *borrows) find(at *hir.Part, p hir.Part) {
	if *at&p != p {
		*at |= p
		b.found = true
	}
}

// part says whether the loan of a parameter is of the parameter itself or of
// what it borrows.
func (b *borrows) part(l *loan) hir.Part {
	if l.inner || b.f.Locals[l.param].Type.Kind != types.Ref {
		return hir.Inside
	}
	return hir.Itself
}

// callee returns the function that c calls, if it is known what that hands on.
func (b *borrows) callee(c *mir.Call) *mir.Func {
	f := b.p.BySym[c.Sym]
	if c.Sym == "" || f == nil || f.Lends == nil || len(c.Args) != f.NParams {
		return nil
	}
	return f
}

// lent returns the loans of the given part of an argument.
func (b *borrows) lent(s *lstate, o *mir.Operand, part hir.Part) flow.Bits {
	t := b.opType(o)
	switch {
	case part == 0:
		return b.set()
	case t != nil && t.Kind == types.Ref && t.Elem.Kind == types.Func:
	case o.Kind != mir.OpConst && b.changer(o.Place) && carriesFunc(t):
		// A copy of a closure that changes what it borrowed has it to itself.
	case part == hir.Inside:
		return b.inside(s, o)
	case part == hir.Itself && t.Kind == types.Ref && o.Kind != mir.OpConst && len(o.Place.Proj) == 0 && s.at[o.Place.Local] != nil && hasRef(t.Elem):
		// If t has no borrow in it, what it borrows still matters: it can be a
		// list that Improve made of views (pieces.go).
		return s.at[o.Place.Local]
	}
	return b.operand(s, o)
}

// explain keeps a note for the error about a conflict with the loans of
// argument i, which f hands back itself.
func (b *borrows) explain(s *lstate, f *mir.Func, i int, o *mir.Operand) {
	if t := b.f.Locals[o.Place.Local].Type; o.Kind == mir.OpConst || t.Kind != types.Ref || s.at[o.Place.Local] == nil || !hasRef(t.Elem) || f.Lends.Written {
		return
	}
	at := f.Lends.Where[i]
	s.at[o.Place.Local].Each(func(k int) {
		if b.why[k] == "" {
			b.why[k] = fmt.Sprintf("the result of %s borrows %s itself, not only what it borrows (%s)", f.Sym, f.Locals[i+1].Name, at)
		}
	})
}

// mixes reports a parameter that has a &mut inside. What that refers to is not
// the parameter's own, and a borrow that is in the parameter as well could be of
// anything, even of the same value.
func mixes(t *types.Type) bool {
	if t.Kind == types.Ref {
		t = t.Elem
	}
	return lendsOn(t, true)
}

// handsOver reports whether borrows may be stored through parameter p: what
// comes from the other parameters, which the callers then know of, and what p
// borrows already.
func (b *borrows) handsOver(p int, in flow.Bits) bool {
	env := b.f.NParams // of a closure
	ok := !b.f.IsClosure || p != env
	if t := b.f.Locals[p].Type; t.Kind == types.Ref && ownsFuncs(t.Elem) {
		ok = false // callers go by what func values hold (contents)
	}
	in.Each(func(k int) {
		switch l := &b.loans[k]; {
		case b.f.IsClosure && l.param == env, l.view != nil:
			ok = false
		case l.param < 0:
			ok = ok && b.far(l)
		case l.param == p && (b.part(l) == hir.Itself || mixes(b.f.Locals[p].Type)):
			ok = false // itself
		}
	})
	if !ok || !b.finding {
		return ok
	}
	in.Each(func(k int) {
		if l := &b.loans[k]; l.param >= 1 && l.param != p {
			b.find(&b.f.Lends.Store[p-1][l.param-1], b.part(l))
		}
	})
	return true
}

// checkClones refuses a clone method that hands back a borrow of what it was
// called on. The library copies lists and maps with it, and their copies may
// not depend on the original.
func checkClones(p *mir.Program, d *diag.List) {
	for _, f := range p.Funcs {
		if f.Clones && f.Lends != nil && f.NParams == 1 && f.Lends.Result[0]&hir.Itself != 0 {
			d.Errorf(f.Lends.Where[0], "clone can't return a borrow of %q itself: the copy has to do without the original", f.Locals[1].Name).
				Help = "copy what is borrowed too, or give the method another name"
		}
	}
}
