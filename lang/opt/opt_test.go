package opt

import (
	"testing"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

// loop builds: for i := start; i < len(xs); i += step { body; xs[i+off] }
type loop struct {
	u                    *types.Universe
	f                    *mir.Func
	head, body, exit     *mir.Block
	i, n, m, c, idx, ref mir.LocalID
	xs                   mir.LocalID
	intT                 *types.Type
}

func k(t *types.Type, v int64) mir.Operand {
	return mir.Operand{Kind: mir.OpConst, Type: t, Const: v}
}

func build(start, step, off int64, inBody func(l *loop)) *loop {
	u := types.NewUniverse()
	it := u.Basic(types.Int64)
	f := &mir.Func{Sym: "t"}
	l := &loop{u: u, f: f, intT: it}
	v := func(n string, t *types.Type) mir.LocalID { return f.NewLocal(n, t, ast.Pos{}) }
	v("", u.Basic(types.Void))
	f.NParams = 1
	l.xs = v("xs", u.RefMut(u.List(it)))
	l.i, l.n, l.m, l.c, l.idx = v("i", it), v("", it), v("", it), v("", u.Basic(types.Bool)), v("", it)
	l.ref = v("", u.RefMut(u.List(it)))
	cp := func(id mir.LocalID) mir.Operand {
		return mir.Operand{Kind: mir.OpCopy, Place: mir.L(id), Type: f.Locals[id].Type}
	}
	entry := f.NewBlock()
	l.head, l.body, l.exit = f.NewBlock(), f.NewBlock(), f.NewBlock()
	l.head.Loop = true
	list := mir.L(l.xs).With(mir.Proj{Kind: mir.ProjDeref, Type: u.List(it)})
	add := func(b *mir.Block, id mir.LocalID, x mir.Rvalue) {
		b.Stmts = append(b.Stmts, &mir.Assign{Dst: mir.L(id), X: x})
	}
	add(entry, l.i, &mir.Use{X: k(it, start)})
	entry.Term = &mir.Goto{To: l.head}
	add(l.head, l.n, &mir.Len{Place: list})
	add(l.head, l.c, &mir.Binary{Op: "<", X: cp(l.i), Y: cp(l.n)})
	l.head.Term = &mir.If{Cond: cp(l.c), Then: l.body, Else: l.exit}
	if inBody != nil {
		inBody(l)
	}
	add(l.body, l.idx, &mir.Binary{Op: "+", X: cp(l.i), Y: k(it, off)})
	add(l.body, l.m, &mir.Len{Place: list})
	l.body.Stmts = append(l.body.Stmts, &mir.BoundsCheck{Idx: cp(l.idx), Len: cp(l.m)})
	add(l.body, l.i, &mir.Binary{Op: "+", X: cp(l.i), Y: k(it, step)})
	l.body.Term = &mir.Goto{To: l.head}
	l.exit.Term = &mir.Return{}
	return l
}

func checks(f *mir.Func) (n int) {
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if _, ok := s.(*mir.BoundsCheck); ok {
				n++
			}
		}
	}
	return
}

func run(f *mir.Func) {
	Run(&mir.Program{Funcs: []*mir.Func{f}}, Options{NoStack: true})
}

func TestBoundsElim(t *testing.T) {
	shrink := func(l *loop) {
		// xs.pop() between the test and the access.
		list := mir.L(l.xs).With(mir.Proj{Kind: mir.ProjDeref, Type: l.u.List(l.intT)})
		l.body.Stmts = append(l.body.Stmts,
			&mir.Assign{Dst: mir.L(l.ref), X: &mir.Ref{Place: list, Mut: true}},
			&mir.Call{Sym: "pop", Dst: mir.L(0), Args: []mir.Operand{{Kind: mir.OpMove, Place: mir.L(l.ref), Type: l.f.Locals[l.ref].Type}}})
	}
	bump := func(l *loop) {
		l.body.Stmts = append(l.body.Stmts, &mir.Assign{Dst: mir.L(l.i), X: &mir.Binary{Op: "+",
			X: mir.Operand{Kind: mir.OpCopy, Place: mir.L(l.i), Type: l.intT}, Y: k(l.intT, 1)}})
	}
	for _, c := range []struct {
		name             string
		start, step, off int64
		body             func(*loop)
		left             int
	}{
		{"counting loop", 0, 1, 0, nil, 0},
		{"negative start", -1, 1, 0, nil, 1},
		{"i+1 may be len", 0, 1, 1, nil, 1},
		{"large step may wrap", 0, 1 << 62, 0, nil, 1},
		{"stride within bounds", 0, 4, 0, nil, 0},
		{"i-1 from zero", 0, 1, -1, nil, 1},
		{"i-1 from one", 1, 1, -1, nil, 0},
		{"list shrunk", 0, 1, 0, shrink, 1},
		{"index moved", 0, 1, 0, bump, 1},
	} {
		l := build(c.start, c.step, c.off, c.body)
		run(l.f)
		if got := checks(l.f); got != c.left {
			t.Errorf("%s: %d checks left, want %d", c.name, got, c.left)
		}
	}
}

func TestRepeatedIndexAndTwoPhase(t *testing.T) {
	for _, mutate := range []bool{false, true} {
		u := types.NewUniverse()
		it := u.Basic(types.Int64)
		lt := u.List(it)
		f := &mir.Func{Sym: "t", NParams: 1}
		f.NewLocal("", u.Basic(types.Void), ast.Pos{})
		i := f.NewLocal("i", it, ast.Pos{})
		xs := f.NewLocal("xs", lt, ast.Pos{})
		r := f.NewLocal("", u.RefMut(lt), ast.Pos{})
		n := f.NewLocal("", it, ast.Pos{})
		b := f.NewBlock()
		op := func(id mir.LocalID) mir.Operand {
			return mir.Operand{Kind: mir.OpCopy, Place: mir.L(id), Type: f.Locals[id].Type}
		}
		check := func() {
			b.Stmts = append(b.Stmts, &mir.Assign{Dst: mir.L(n), X: &mir.Len{Place: mir.L(xs)}},
				&mir.BoundsCheck{Idx: op(i), Len: op(n)})
		}
		// Two-phase: borrow, read, then the call mutates.
		if mutate {
			b.Stmts = append(b.Stmts, &mir.Assign{Dst: mir.L(r), X: &mir.Ref{Place: mir.L(xs), Mut: true}})
		}
		check()
		if mutate {
			o := op(r)
			o.Kind = mir.OpMove
			b.Stmts = append(b.Stmts, &mir.Call{Sym: "pop", Dst: mir.L(0), Args: []mir.Operand{o}})
		}
		check()
		b.Term = &mir.Return{}
		run(f)
		want := 1
		if mutate {
			want = 2
		}
		if got := checks(f); got != want {
			t.Errorf("mutate=%v: %d checks, want %d", mutate, got, want)
		}
	}
}

func TestDropElide(t *testing.T) {
	u := types.NewUniverse()
	s := u.Basic(types.String)
	f := &mir.Func{Sym: "t", NParams: 1}
	f.NewLocal("", u.Basic(types.Void), ast.Pos{})
	p := f.NewLocal("p", s, ast.Pos{})
	a := f.NewLocal("a", s, ast.Pos{})
	bb := f.NewLocal("b", s, ast.Pos{})
	b := f.NewBlock()
	lit := mir.Operand{Kind: mir.OpConst, Type: s, Const: "x"}
	mv := mir.Operand{Kind: mir.OpMove, Place: mir.L(p), Type: s}
	b.Stmts = []mir.Stmt{
		&mir.Assign{Dst: mir.L(a), X: &mir.Use{X: lit}},
		&mir.Assign{Dst: mir.L(bb), X: &mir.Use{X: mv}},
		&mir.Drop{Place: mir.L(a)},  // literal: goes
		&mir.Drop{Place: mir.L(bb)}, // unknown: stays
	}
	b.Term = &mir.Return{}
	run(f)
	if len(b.Stmts) != 3 {
		t.Errorf("got %d statements, want 3", len(b.Stmts))
	}
}

func TestForwardAndFacts(t *testing.T) {
	u := types.NewUniverse()
	s := u.Basic(types.String)
	mk := func(borrow bool) *mir.Func {
		f := &mir.Func{Sym: "t"}
		f.NewLocal("", u.Basic(types.Void), ast.Pos{})
		x := f.NewLocal("x", s, ast.Pos{})
		tmp := f.NewLocal("", s, ast.Pos{})
		r := f.NewLocal("", u.Ref(s), ast.Pos{})
		b := f.NewBlock()
		if borrow {
			b.Stmts = append(b.Stmts, &mir.Assign{Dst: mir.L(r), X: &mir.Ref{Place: mir.L(x)}})
		}
		b.Stmts = append(b.Stmts, &mir.Call{Sym: "g", Dst: mir.L(tmp)},
			&mir.Assign{Dst: mir.L(x), X: &mir.Use{X: mir.Operand{Kind: mir.OpMove, Place: mir.L(tmp), Type: s}}})
		b.Term = &mir.Return{}
		return f
	}
	for _, borrow := range []bool{false, true} {
		f := mk(borrow)
		p := &mir.Program{Funcs: []*mir.Func{f}, BySym: map[string]*mir.Func{}}
		Run(p, Options{NoStack: true})
		want := 1
		if borrow {
			want = 3
		}
		if got := len(f.Blocks[0].Stmts); got != want {
			t.Errorf("borrow=%v: %d statements, want %d", borrow, got, want)
		}
	}
	die := &mir.Func{Sym: "die"}
	die.NewLocal("", u.Basic(types.Void), ast.Pos{})
	die.NewBlock().Term = &mir.Panic{}
	ok := &mir.Func{Sym: "ok"}
	ok.NewLocal("", u.Basic(types.Void), ast.Pos{})
	ok.NewBlock().Term = &mir.Return{}
	Run(&mir.Program{Funcs: []*mir.Func{die, ok}, BySym: map[string]*mir.Func{}}, Options{NoStack: true})
	if !die.Cold || ok.Cold || !ok.Facts.NoAlloc {
		t.Errorf("cold=%v,%v noalloc=%v", die.Cold, ok.Cold, ok.Facts.NoAlloc)
	}
}
