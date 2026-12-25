package opt

import (
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
)

// forward turns `t = rvalue; x = move t` into `x = rvalue`, so that large
// values are built where they end up.
//
// Sound when t is an unnamed temporary with exactly this one definition and one
// use, the statements are adjacent, x is never borrowed or address-taken (so
// the rvalue or callee cannot see x while writing it) and the rvalue does not
// mention x.
func forward(f *mir.Func) {
	g := flow.NewGraph(f)
	n := len(f.Locals)
	defs, uses := make([]int, n), make([]int, n)
	borrowed := make([]bool, n)
	count := func(p mir.Place, a flow.Acc, _ *mir.Operand) {
		switch {
		case a == flow.Write && len(p.Proj) == 0:
			defs[p.Local]++
		case a == flow.Dead, a == flow.Drop:
		default:
			uses[p.Local]++
		}
		if a == flow.Borrow || a == flow.BorrowMut {
			borrowed[p.Local] = true
		}
	}
	for _, b := range g.Order {
		for _, s := range b.Stmts {
			flow.Stmt(s, count)
			switch s := s.(type) {
			case *mir.Keep:
				uses[s.Local]++
			case *mir.Forget:
				uses[s.Local]++
			case *mir.Drop:
				uses[s.Place.Local]++
			case *mir.Hold:
				uses[s.Holder]++
				for _, a := range s.Args {
					flow.Operand(&a, count)
				}
			}
		}
		flow.Term(b.Term, count)
	}
	temp := func(p mir.Place) bool {
		l := int(p.Local)
		return len(p.Proj) == 0 && l > f.NParams && f.Locals[l].Name == "" && defs[l] == 1 && uses[l] == 1
	}
	for _, b := range g.Order {
		out := b.Stmts[:0]
		for _, s := range b.Stmts {
			if len(out) > 0 && retarget(f, out[len(out)-1], s, temp, borrowed) {
				continue
			}
			out = append(out, s)
		}
		b.Stmts = out
	}
}

// retarget points prev's destination at next's and reports whether next is now
// redundant.
func retarget(f *mir.Func, prev, next mir.Stmt, temp func(mir.Place) bool, borrowed []bool) bool {
	a, ok := next.(*mir.Assign)
	if !ok || len(a.Dst.Proj) != 0 || borrowed[a.Dst.Local] {
		return false
	}
	use, ok := a.X.(*mir.Use)
	if !ok || use.X.Kind == mir.OpConst || !temp(use.X.Place) {
		return false
	}
	var dst *mir.Place
	switch p := prev.(type) {
	case *mir.Assign:
		dst = &p.Dst
	case *mir.Call:
		dst = &p.Dst
	default:
		return false
	}
	t := use.X.Place.Local
	if len(dst.Proj) != 0 || dst.Local != t || f.Locals[t].Type != f.Locals[a.Dst.Local].Type {
		return false
	}
	mentions := false
	flow.Stmt(prev, func(p mir.Place, acc flow.Acc, _ *mir.Operand) {
		if p.Local == a.Dst.Local {
			mentions = true
		}
	})
	if mentions {
		return false
	}
	*dst = a.Dst
	return true
}
