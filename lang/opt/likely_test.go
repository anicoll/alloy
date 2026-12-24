package opt

import (
	"testing"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

func TestExpectSuccess(t *testing.T) {
	u := types.NewUniverse()
	res := &types.Type{Kind: types.Enum, Named: &types.Named{Name: "Result[int]"}}
	for _, c := range []struct{ then, els, want int }{
		{1, 0, 2}, // Err in then
		{0, 1, 1}, // Err in else
		{1, 1, 0},
		{0, 0, 0},
	} {
		f := &mir.Func{Sym: "t"}
		f.NewLocal("", res, ast.Pos{})
		b := f.NewLocal("", u.Basic(types.Bool), ast.Pos{})
		head, x, y := f.NewBlock(), f.NewBlock(), f.NewBlock()
		br := &mir.If{Cond: mir.Operand{Place: mir.L(b), Type: f.Locals[b].Type}, Then: x, Else: y}
		head.Term = br
		for _, a := range []struct {
			b *mir.Block
			v int
		}{{x, c.then}, {y, c.els}} {
			a.b.Stmts = []mir.Stmt{&mir.Assign{Dst: mir.L(0), X: &mir.Aggregate{Type: res, V: a.v}}}
			a.b.Term = &mir.Return{}
		}
		expectSuccess(f)
		if br.Likely != c.want {
			t.Errorf("Err in then=%d else=%d: Likely %d, want %d", c.then, c.els, br.Likely, c.want)
		}
	}
}
