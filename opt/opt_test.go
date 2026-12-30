package opt

import (
	"testing"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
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

// TestMidpointBounds builds the binary-search shape
// mid = lo + (hi-lo)/2 with hi = len(xs): the check on mid goes, and the
// division becomes a shift because hi-lo >= 0 is known.
func TestMidpointBounds(t *testing.T) {
	u := types.NewUniverse()
	it := u.Basic(types.Int64)
	lt := u.List(it)
	f := &mir.Func{Sym: "find", NParams: 2}
	f.NewLocal("", it, ast.Pos{})
	xs := f.NewLocal("xs", u.Ref(lt), ast.Pos{})
	want := f.NewLocal("want", it, ast.Pos{})
	lo := f.NewLocal("lo", it, ast.Pos{})
	hi := f.NewLocal("hi", it, ast.Pos{})
	r := f.NewLocal("", u.Ref(lt), ast.Pos{})
	c := f.NewLocal("", u.Basic(types.Bool), ast.Pos{})
	mid := f.NewLocal("mid", it, ast.Pos{})
	half := f.NewLocal("", it, ast.Pos{})
	span := f.NewLocal("", it, ast.Pos{})
	cmp := f.NewLocal("", u.Basic(types.Bool), ast.Pos{})
	n := f.NewLocal("", it, ast.Pos{})
	cp := func(id mir.LocalID) mir.Operand {
		return mir.Operand{Kind: mir.OpCopy, Place: mir.L(id), Type: f.Locals[id].Type}
	}
	deref := mir.L(xs).With(mir.Proj{Kind: mir.ProjDeref, Type: lt})
	bb0, bb1, bb2 := f.NewBlock(), f.NewBlock(), f.NewBlock()
	bb3, bb4, bb5, bb6 := f.NewBlock(), f.NewBlock(), f.NewBlock(), f.NewBlock()
	bb1.Loop = true
	add := func(b *mir.Block, id mir.LocalID, x mir.Rvalue) {
		b.Stmts = append(b.Stmts, &mir.Assign{Dst: mir.L(id), X: x})
	}
	add(bb0, lo, &mir.Use{X: k(it, 0)})
	add(bb0, r, &mir.Use{X: cp(xs)})
	add(bb0, hi, &mir.Len{Place: mir.L(r).With(mir.Proj{Kind: mir.ProjDeref, Type: lt})})
	bb0.Term = &mir.Goto{To: bb1}
	add(bb1, c, &mir.Binary{Op: "<", X: cp(lo), Y: cp(hi)})
	bb1.Term = &mir.If{Cond: cp(c), Then: bb2, Else: bb3}
	add(bb2, span, &mir.Binary{Op: "-", X: cp(hi), Y: cp(lo)})
	add(bb2, half, &mir.Binary{Op: "/", X: cp(span), Y: k(it, 2)})
	add(bb2, mid, &mir.Binary{Op: "+", X: cp(lo), Y: cp(half)})
	add(bb2, n, &mir.Len{Place: deref})
	bb2.Stmts = append(bb2.Stmts, &mir.BoundsCheck{Idx: cp(mid), Len: cp(n)})
	add(bb2, cmp, &mir.Binary{Op: "<", X: cp(mid), Y: cp(want)})
	bb2.Term = &mir.If{Cond: cp(cmp), Then: bb4, Else: bb5}
	add(bb3, 0, &mir.Use{X: cp(lo)})
	bb3.Term = &mir.Return{}
	add(bb4, lo, &mir.Binary{Op: "+", X: cp(mid), Y: k(it, 1)})
	bb4.Term = &mir.Goto{To: bb6}
	add(bb5, hi, &mir.Use{X: cp(mid)})
	bb5.Term = &mir.Goto{To: bb6}
	bb6.Term = &mir.Goto{To: bb1}
	run(f)
	if got := checks(f); got != 0 {
		t.Errorf("%d checks left, want 0", got)
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if a, ok := s.(*mir.Assign); ok && a.Dst.Local == half {
				if bin, ok := a.X.(*mir.Binary); ok && bin.Op != ">>" {
					t.Errorf("half = span %s 2, want >>", bin.Op)
				}
			}
		}
	}
}

// TestMidpointStaleSpan is TestMidpointBounds except hi is reassigned to a
// len-bounded value after span = hi-lo but before mid = lo+span/2. The
// midpoint facts describe the hi span was computed from, not the current
// hi, so the check on mid must survive: mid can exceed len.
func TestMidpointStaleSpan(t *testing.T) {
	u := types.NewUniverse()
	it := u.Basic(types.Int64)
	lt := u.List(it)
	f := &mir.Func{Sym: "find", NParams: 2}
	f.NewLocal("", it, ast.Pos{})
	xs := f.NewLocal("xs", u.Ref(lt), ast.Pos{})
	want := f.NewLocal("want", it, ast.Pos{})
	lo := f.NewLocal("lo", it, ast.Pos{})
	hi := f.NewLocal("hi", it, ast.Pos{})
	capL := f.NewLocal("cap", it, ast.Pos{})
	r := f.NewLocal("", u.Ref(lt), ast.Pos{})
	c := f.NewLocal("", u.Basic(types.Bool), ast.Pos{})
	mid := f.NewLocal("mid", it, ast.Pos{})
	half := f.NewLocal("", it, ast.Pos{})
	span := f.NewLocal("", it, ast.Pos{})
	cmp := f.NewLocal("", u.Basic(types.Bool), ast.Pos{})
	n := f.NewLocal("", it, ast.Pos{})
	cp := func(id mir.LocalID) mir.Operand {
		return mir.Operand{Kind: mir.OpCopy, Place: mir.L(id), Type: f.Locals[id].Type}
	}
	deref := mir.L(xs).With(mir.Proj{Kind: mir.ProjDeref, Type: lt})
	bb0, bb1, bb2 := f.NewBlock(), f.NewBlock(), f.NewBlock()
	bb3, bb4, bb5, bb6 := f.NewBlock(), f.NewBlock(), f.NewBlock(), f.NewBlock()
	bb1.Loop = true
	add := func(b *mir.Block, id mir.LocalID, x mir.Rvalue) {
		b.Stmts = append(b.Stmts, &mir.Assign{Dst: mir.L(id), X: x})
	}
	add(bb0, lo, &mir.Use{X: k(it, 0)})
	add(bb0, r, &mir.Use{X: cp(xs)})
	add(bb0, capL, &mir.Len{Place: mir.L(r).With(mir.Proj{Kind: mir.ProjDeref, Type: lt})})
	add(bb0, hi, &mir.Binary{Op: "+", X: cp(capL), Y: k(it, 1000)})
	bb0.Term = &mir.Goto{To: bb1}
	add(bb1, c, &mir.Binary{Op: "<", X: cp(lo), Y: cp(capL)})
	bb1.Term = &mir.If{Cond: cp(c), Then: bb2, Else: bb3}
	add(bb2, span, &mir.Binary{Op: "-", X: cp(hi), Y: cp(lo)})
	add(bb2, hi, &mir.Use{X: cp(capL)})
	add(bb2, half, &mir.Binary{Op: "/", X: cp(span), Y: k(it, 2)})
	add(bb2, mid, &mir.Binary{Op: "+", X: cp(lo), Y: cp(half)})
	add(bb2, n, &mir.Len{Place: deref})
	bb2.Stmts = append(bb2.Stmts, &mir.BoundsCheck{Idx: cp(mid), Len: cp(n)})
	add(bb2, cmp, &mir.Binary{Op: "<", X: cp(mid), Y: cp(want)})
	bb2.Term = &mir.If{Cond: cp(cmp), Then: bb4, Else: bb5}
	add(bb3, 0, &mir.Use{X: cp(lo)})
	bb3.Term = &mir.Return{}
	add(bb4, lo, &mir.Binary{Op: "+", X: cp(mid), Y: k(it, 1)})
	bb4.Term = &mir.Goto{To: bb6}
	add(bb5, hi, &mir.Use{X: cp(mid)})
	bb5.Term = &mir.Goto{To: bb6}
	bb6.Term = &mir.Goto{To: bb1}
	run(f)
	if got := checks(f); got != 1 {
		t.Errorf("%d checks left, want 1 (mid from stale span can exceed len)", got)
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
