package opt

import (
	"testing"

	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

// A box made in a loop while the box of the round before may still be alive
// can't have one place in the frame. No source program gives this with a single
// allocation, since a box variable always starts with a value, so it is built by
// hand.
func TestFrameLoop(t *testing.T) {
	for _, c := range []struct {
		name      string
		dropFirst bool
		heap      int
	}{
		{"dropped after the next is made", false, 1},
		{"dropped before the next is made", true, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := types.NewUniverse()
			integer, boolean := u.Basic(types.Int64), u.Basic(types.Bool)
			box, raw := u.Box(integer), u.RawPtr(integer)
			f := &mir.Func{Sym: "f"}
			void := f.NewLocal("", u.Basic(types.Void), f.Pos)
			p, cur, last := f.NewLocal("", raw, f.Pos), f.NewLocal("cur", box, f.Pos), f.NewLocal("last", box, f.Pos)
			more := f.NewLocal("", boolean, f.Pos)
			one := mir.Operand{Kind: mir.OpConst, Type: integer, Const: int64(1)}
			get := func(k mir.OperandKind, l mir.LocalID) mir.Operand {
				return mir.Operand{Kind: k, Place: mir.L(l), Type: f.Locals[l].Type}
			}
			entry, loop, exit := f.NewBlock(), f.NewBlock(), f.NewBlock()
			entry.Term = &mir.Goto{To: loop}
			drop := &mir.Drop{Place: mir.L(last)}
			made := []mir.Stmt{
				&mir.Assign{Dst: mir.L(p), X: &mir.Intrinsic{Op: hir.MemAlloc, TArgs: []*types.Type{integer}, Args: []mir.Operand{one}, Type: raw}},
				&mir.Assign{Dst: mir.L(void), X: &mir.Intrinsic{Op: hir.PtrStore, Args: []mir.Operand{get(mir.OpCopy, p), one}}},
				&mir.Assign{Dst: mir.L(cur), X: &mir.Cast{X: get(mir.OpCopy, p), To: box}},
			}
			if c.dropFirst {
				loop.Stmts = append([]mir.Stmt{drop}, made...)
			} else {
				loop.Stmts = append(made, drop)
			}
			loop.Stmts = append(loop.Stmts,
				&mir.Assign{Dst: mir.L(last), X: &mir.Use{X: get(mir.OpMove, cur)}},
				&mir.Assign{Dst: mir.L(more), X: &mir.Binary{Op: "==", X: one, Y: one}})
			loop.Term = &mir.If{Cond: get(mir.OpCopy, more), Then: loop, Else: exit}
			exit.Stmts = []mir.Stmt{&mir.Drop{Place: mir.L(last)}, &mir.StorageDead{Local: last}}
			exit.Term = &mir.Return{}
			prog := &mir.Program{U: u, Funcs: []*mir.Func{f}, BySym: map[string]*mir.Func{"f": f}}
			newFramer(prog).run(f)
			if err := mir.Verify(prog); err != nil {
				t.Fatal(err)
			}
			heap := 0
			for _, s := range loop.Stmts {
				if _, in := intrinsicOf(s, hir.MemAlloc); in != nil {
					heap++
				}
			}
			if heap != c.heap {
				t.Errorf("%d allocations left, want %d", heap, c.heap)
			}
		})
	}
}
