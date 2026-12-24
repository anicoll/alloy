package opt

import (
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
	"github.com/anicoll/alloy/lang/types"
)

const maxStackElems = 32

// stackLists puts the storage of a small list literal in the frame.
//
// Sound when the list has this one definition and is afterwards only read,
// shared-borrowed and dropped: it can't grow, be moved out of the function or
// be overwritten, and the borrow checker keeps every shared borrow inside the
// frame. Its cap becomes 0, "storage not owned", so the drop frees nothing.
func stackLists(u *types.Universe, f *mir.Func) {
	g := flow.NewGraph(f)
	n := len(f.Locals)
	defs, fixed := make([]int, n), make([]bool, n)
	for i := 0; i <= f.NParams; i++ {
		fixed[i] = true
	}
	alloc := map[mir.LocalID]*mir.Assign{} // p = MemAlloc(const)
	visit := func(p mir.Place, a flow.Acc, _ *mir.Operand) {
		switch {
		case a == flow.Write && len(p.Proj) == 0:
			defs[p.Local]++
		case a == flow.Write || a == flow.BorrowMut || a == flow.Move:
			fixed[p.Local] = true
		}
	}
	for _, b := range g.Order {
		for _, s := range b.Stmts {
			flow.Stmt(s, visit)
			if a, ok := s.(*mir.Assign); ok && len(a.Dst.Proj) == 0 {
				if in, ok := a.X.(*mir.Intrinsic); ok && in.Op == hir.MemAlloc {
					alloc[a.Dst.Local] = a
				}
			}
		}
		flow.Term(b.Term, visit)
	}
	var pending []func()
	for _, b := range g.Order {
		for _, s := range b.Stmts {
			a, ok := s.(*mir.Assign)
			if !ok || len(a.Dst.Proj) != 0 {
				continue
			}
			in, ok := a.X.(*mir.Intrinsic)
			l := a.Dst.Local
			if !ok || in.Op != hir.ListFromRaw || len(in.Args) != 3 || defs[l] != 1 || fixed[l] ||
				in.Args[0].Kind == mir.OpConst {
				continue
			}
			raw := in.Args[0].Place.Local
			m := alloc[raw]
			size, isConst := in.Args[2].Const.(int64)
			t := f.Locals[l].Type
			if m == nil || defs[raw] != 1 || !isConst || size < 1 || size > maxStackElems || t.Kind != types.List ||
				!(t.Elem.IsNumber() || t.Elem.Kind == types.Bool || t.Elem.Kind == types.String) ||
				m.X.(*mir.Intrinsic).Args[0].Const != any(size) {
				continue
			}
			arr := u.Array(size, t.Elem)
			store := f.NewLocal("", arr, a.Pos)
			ref := f.NewLocal("", u.RefMut(arr), a.Pos)
			// The allocation, earlier in the program, becomes the address of
			// the array.
			m.X = &mir.Intrinsic{Op: hir.PtrOfPlace, Type: f.Locals[raw].Type,
				Args: []mir.Operand{{Kind: mir.OpMove, Place: mir.L(ref), Type: f.Locals[ref].Type}}}
			pending = append(pending, func() { insertBefore(f, m, store, ref, a) })
			in.Args[2] = mir.Operand{Kind: mir.OpConst, Type: in.Args[2].Type, Const: int64(0)}
		}
	}
	for _, apply := range pending {
		apply()
	}
}

// insertBefore zeroes the array and borrows it just before m.
func insertBefore(f *mir.Func, m *mir.Assign, store, ref mir.LocalID, at *mir.Assign) {
	t := f.Locals[store].Type
	for _, b := range f.Blocks {
		for i, s := range b.Stmts {
			if s == mir.Stmt(m) {
				pre := []mir.Stmt{
					&mir.Assign{Dst: mir.L(store), Pos: at.Pos, X: &mir.Use{X: mir.Operand{Kind: mir.OpConst, Type: t}}},
					&mir.Assign{Dst: mir.L(ref), Pos: at.Pos, X: &mir.Ref{Place: mir.L(store), Mut: true}},
				}
				b.Stmts = append(b.Stmts[:i:i], append(pre, b.Stmts[i:]...)...)
				return
			}
		}
	}
}
