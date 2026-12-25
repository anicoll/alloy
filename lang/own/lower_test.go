package own_test

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/diag"
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/lower"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/opt"
	"github.com/anicoll/alloy/lang/own"
	"github.com/anicoll/alloy/lang/types"
)

// HIR for the shapes lower produces that own has to understand.
type h struct {
	u    *types.Universe
	line int
}

func (b *h) t(t *types.Type) hir.T {
	b.line++
	return hir.T{Ty: t, Pos: ast.Pos{File: "t.alloy", Line: b.line, Col: 1}}
}
func (b *h) v(l *hir.Local) *hir.Var { return &hir.Var{T: b.t(l.Type), Local: l} }
func (b *h) int(n int64) *hir.Const {
	return &hir.Const{T: b.t(b.u.Basic(types.Int64)), V: n}
}
func (b *h) let(l *hir.Local, e hir.Expr) *hir.Let {
	return &hir.Let{Local: l, Init: e, Pos: b.t(nil).Pos}
}
func (b *h) do(e hir.Expr) *hir.ExprStmt { return &hir.ExprStmt{X: e, Pos: b.t(nil).Pos} }

// run lowers one main body and returns the errors; if there are none it also
// elaborates, optimises and verifies the result.
func (b *h) run(t *testing.T, want string, funcs []*hir.Func, stmts ...hir.Stmt) *mir.Program {
	t.Helper()
	main := &hir.Func{Sym: "main.main", Result: b.u.Basic(types.Void), Body: &hir.Block{Stmts: stmts}}
	p := lower.Lower(&hir.Program{U: b.u, Funcs: append(funcs, main), Main: main})
	if err := mir.Verify(p); err != nil {
		t.Fatalf("lower: %v", err)
	}
	var d diag.List
	own.Check(p, &d)
	var out strings.Builder
	d.Print(&out)
	if want != "" {
		if !strings.Contains(out.String(), want) {
			t.Errorf("want %q, got:\n%s", want, out.String())
		}
		return p
	}
	if d.HasErrors() {
		mir.Dump(p, &out)
		t.Fatalf("unexpected errors:\n%s", out.String())
	}
	own.Elaborate(p)
	if err := mir.Verify(p); err != nil {
		t.Fatalf("elaborate: %v", err)
	}
	opt.Run(p, opt.Options{})
	if err := mir.Verify(p); err != nil {
		t.Fatalf("opt: %v", err)
	}
	return p
}

func TestLoweredClosure(t *testing.T) {
	for _, readInside := range []bool{false, true} {
		b := &h{u: types.NewUniverse()}
		intT, void := b.u.Basic(types.Int64), b.u.Basic(types.Void)
		refT := b.u.RefMut(intT)
		capt := &hir.Local{Name: "n", Type: refT}
		deref := func() hir.Expr { return &hir.Deref{T: b.t(intT), X: b.v(capt)} }
		body := &hir.Func{Sym: "main.inc", Result: void, Captures: []*hir.Local{capt}, Body: &hir.Block{Stmts: []hir.Stmt{
			&hir.Assign{Place: deref(), Value: &hir.Binary{T: b.t(intT), Op: "+",
				X: &hir.Copy{T: b.t(intT), Place: deref()}, Y: b.int(1)}},
		}}}
		ft := b.u.Func(nil, void)
		n := &hir.Local{Name: "n", Type: intT}
		x := &hir.Local{Name: "x", Type: intT}
		inc := &hir.Local{Name: "inc", Type: ft}
		call := func() hir.Stmt {
			return b.do(&hir.Call{T: b.t(void), Ptr: &hir.Borrow{T: b.t(b.u.Ref(ft)), Place: b.v(inc)}})
		}
		read := b.let(x, &hir.Copy{T: b.t(intT), Place: b.v(n)})
		stmts := []hir.Stmt{b.let(n, b.int(0)),
			b.let(inc, &hir.Closure{T: b.t(ft), Fn: body,
				Captured: []hir.Expr{&hir.Borrow{T: b.t(refT), Place: b.v(n), Mut: true}}}),
			call()}
		want := ""
		if readInside {
			stmts = append(stmts, read, call())
			want = `cannot use "n"`
		} else {
			stmts = append(stmts, call(), read)
		}
		b.run(t, want, []*hir.Func{body}, stmts...)
	}
}

func TestLoweredMatchAndLoop(t *testing.T) {
	b := &h{u: types.NewUniverse()}
	intT, void, str := b.u.Basic(types.Int64), b.u.Basic(types.Void), b.u.Basic(types.String)
	boolT, lt := b.u.Basic(types.Bool), b.u.List(intT)
	op, _ := b.u.NamedType(types.Enum, "Option[string]")
	op.Named.Variants = []types.Variant{{Name: "None"}, {Name: "Some", Types: []*types.Type{str}}}

	o := &hir.Local{Name: "o", Type: op}
	s := &hir.Local{Name: "s", Type: str}
	match := &hir.Match{T: b.t(void), X: &hir.Move{T: b.t(op), Place: b.v(o)}, ByMove: true, Exhaustive: true,
		Arms: []*hir.Arm{
			{Pat: &hir.VariantPat{Type: op, Variant: 1, Args: []hir.Pat{&hir.BindPat{Local: s, Mode: hir.BindMove}}},
				Body: &hir.BlockExpr{T: b.t(void), Block: &hir.Block{}}},
			{Pat: &hir.WildPat{}, Body: &hir.BlockExpr{T: b.t(void), Block: &hir.Block{}}},
		}}

	xs := &hir.Local{Name: "xs", Type: lt}
	i := &hir.Local{Name: "i", Type: intT}
	sum := &hir.Local{Name: "sum", Type: intT}
	read := func() hir.Expr { return &hir.Copy{T: b.t(intT), Place: b.v(i)} }
	loop := &hir.Loop{
		Cond: &hir.Binary{T: b.t(boolT), Op: "<", X: read(), Y: &hir.Intrinsic{T: b.t(intT), Op: hir.Len,
			Args: []hir.Expr{&hir.Borrow{T: b.t(b.u.Ref(lt)), Place: b.v(xs)}}}},
		Body: &hir.Block{Stmts: []hir.Stmt{&hir.Assign{Place: b.v(sum), Value: &hir.Copy{T: b.t(intT),
			Place: &hir.Index{T: b.t(intT), X: b.v(xs), I: read()}}}}},
		Post: &hir.Block{Stmts: []hir.Stmt{&hir.Assign{Place: b.v(i), Value: &hir.Binary{T: b.t(intT), Op: "+", X: read(), Y: b.int(1)}}}},
	}
	p := b.run(t, "", nil,
		b.let(o, &hir.EnumLit{T: b.t(op), Variant: 0}), b.do(match),
		b.let(xs, &hir.ListLit{T: b.t(lt), Elems: []hir.Expr{b.int(1), b.int(2)}}),
		b.let(i, b.int(0)), b.let(sum, b.int(0)), loop)
	for _, f := range p.Funcs {
		for _, bl := range f.Blocks {
			for _, st := range bl.Stmts {
				if _, ok := st.(*mir.BoundsCheck); ok {
					t.Errorf("%s: bounds check left", f.Sym)
				}
			}
		}
	}
	var dump strings.Builder
	mir.Dump(p, &dump)
	// The literal is only read, so it lives in the frame.
	if !strings.Contains(dump.String(), "ptr_of") {
		t.Error("list literal stayed on the heap")
	}
	if t.Failed() {
		var out strings.Builder
		mir.Dump(p, &out)
		t.Log(out.String())
	}
}
