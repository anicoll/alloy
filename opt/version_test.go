package opt

import (
	"testing"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// versioned passes a loop of build through version alone.
func versioned(l *loop) (fast, slow *mir.Block) {
	n := len(l.f.Blocks)
	version(l.u, l.f)
	for _, b := range l.f.Blocks[n:] {
		if b.Loop {
			fast = b
		}
	}
	return fast, l.head
}

func TestVersion(t *testing.T) {
	list := func(l *loop) mir.Place {
		return mir.L(l.xs).With(mir.Proj{Kind: mir.ProjDeref, Type: l.u.List(l.intT)})
	}
	for _, c := range []struct {
		name      string
		step, off int64
		body      func(*loop)
		fast      bool
	}{
		{"offset", 1, 5, nil, true},
		{"stride", 3, -1, nil, true},
		{"stride too large", 1 << 31, 0, nil, false},
		{"no step", 0, 0, nil, false},
		{"list shrunk", 1, 0, func(l *loop) {
			l.body.Stmts = append(l.body.Stmts,
				&mir.Assign{Dst: mir.L(l.ref), X: &mir.Ref{Place: list(l), Mut: true}},
				&mir.Call{Sym: "pop", Dst: mir.L(0), Args: []mir.Operand{{Kind: mir.OpMove, Place: mir.L(l.ref), Type: l.f.Locals[l.ref].Type}}})
		}, false},
		{"counter set twice", 1, 0, func(l *loop) {
			l.body.Stmts = append(l.body.Stmts, &mir.Assign{Dst: mir.L(l.i), X: &mir.Use{X: k(l.intT, 0)}})
		}, false},
	} {
		l := build(0, c.step, c.off, c.body)
		before := checks(l.f)
		fast, slow := versioned(l)
		if (fast != nil) != c.fast {
			t.Errorf("%s: copy made: %v, want %v", c.name, fast != nil, c.fast)
		}
		if got := checks(l.f); got != before {
			t.Errorf("%s: %d checks, want the %d of the loop as it was", c.name, got, before)
		}
		if fast != nil && !slow.Slow {
			t.Errorf("%s: the loop with the checks isn't marked", c.name)
		}
	}
}

// A check behind a condition may never run, so the loop that keeps it must not
// be made slower.
func TestVersionConditional(t *testing.T) {
	l := build(0, 1, -1, nil)
	then, latch := l.f.NewBlock(), l.f.NewBlock()
	last := len(l.body.Stmts) - 1
	latch.Stmts, then.Stmts, l.body.Stmts = l.body.Stmts[last:], l.body.Stmts[:last:last], nil
	cond := mir.Operand{Kind: mir.OpCopy, Place: mir.L(l.c), Type: l.f.Locals[l.c].Type}
	l.body.Term = &mir.If{Cond: cond, Then: then, Else: latch}
	then.Term, latch.Term = &mir.Goto{To: latch}, &mir.Goto{To: l.head}
	fast, slow := versioned(l)
	if fast == nil || slow.Slow {
		t.Errorf("copy made: %v, marked slow: %v", fast != nil, slow.Slow)
	}
}

// A `?` in the body leaves the loop.
func TestVersionLeft(t *testing.T) {
	l := build(0, 1, 0, nil)
	next := l.f.NewBlock()
	last := len(l.body.Stmts) - 1
	next.Stmts, l.body.Stmts = l.body.Stmts[last:], l.body.Stmts[:last:last]
	next.Term = l.body.Term
	cond := mir.Operand{Kind: mir.OpCopy, Place: mir.L(l.c), Type: l.f.Locals[l.c].Type}
	l.body.Term = &mir.If{Cond: cond, Then: next, Else: l.exit}
	if fast, _ := versioned(l); fast != nil {
		t.Error("copy made")
	}
}

// Reading neighbouring float64 fields through a variable stride is faster
// without vectors made of several rounds. With anything else they may pay.
func TestVersionStrides(t *testing.T) {
	for _, c := range []struct {
		name   string
		elem   types.Kind
		fixed  bool  // the stride is a constant
		fields []int // read of the element; none: all, by a copy used as a whole
		copied bool  // the fields are read of a copy of the element
		scalar bool
	}{
		{"two fields", types.Float64, false, []int{0, 1}, false, true},
		{"two fields of a copy", types.Float64, false, []int{0, 1}, true, true},
		{"whole", types.Float64, false, nil, true, true},
		{"one field", types.Float64, false, []int{1}, false, false},
		{"one field of a copy", types.Float64, false, []int{1}, true, false},
		{"fields apart", types.Float64, false, []int{0, 2}, false, false},
		{"float32", types.Float32, false, []int{0, 1}, false, false},
		{"int", types.Int64, false, []int{0, 1}, false, false},
		{"constant stride", types.Float64, true, []int{0, 1}, false, false},
	} {
		l := build(0, 1, 0, func(l *loop) {
			ft := l.u.Basic(c.elem)
			st := &types.Type{Kind: types.Struct, Named: &types.Named{Name: "S", Fields: []types.Field{{Name: "a", Type: ft}, {Name: "b", Type: ft}, {Name: "c", Type: ft}}}}
			cp := func(p mir.Place, t *types.Type) mir.Operand {
				return mir.Operand{Kind: mir.OpCopy, Place: p, Type: t}
			}
			local := func(t *types.Type) mir.LocalID { return l.f.NewLocal("", t, ast.Pos{}) }
			add := func(x mir.LocalID, r mir.Rvalue) {
				l.body.Stmts = append(l.body.Stmts, &mir.Assign{Dst: mir.L(x), X: r})
			}
			ws, inc, at, n := local(l.u.List(st)), local(l.intT), local(l.intT), local(l.intT)
			by := cp(mir.L(inc), l.intT)
			if c.fixed {
				by = k(l.intT, 3)
			}
			add(at, &mir.Binary{Op: "*", X: cp(mir.L(l.i), l.intT), Y: by})
			add(n, &mir.Len{Place: mir.L(ws)})
			l.body.Stmts = append(l.body.Stmts, &mir.BoundsCheck{Idx: cp(mir.L(at), l.intT), Len: cp(mir.L(n), l.intT)})
			elem := mir.L(ws).With(mir.Proj{Kind: mir.ProjIndex, Idx: cp(mir.L(at), l.intT), Type: st})
			if c.copied {
				x := local(st)
				add(x, &mir.Use{X: cp(elem, st)})
				elem = mir.L(x)
			}
			for _, f := range c.fields {
				add(local(ft), &mir.Use{X: cp(elem.With(mir.Proj{Kind: mir.ProjField, N: f, Type: ft}), ft)})
			}
			if c.fields == nil {
				add(local(st), &mir.Use{X: cp(elem, st)})
			}
		})
		fast, slow := versioned(l)
		if fast == nil {
			t.Errorf("%s: no copy made", c.name)
		} else if fast.Scalar != c.scalar || slow.Scalar {
			t.Errorf("%s: marked %v, the loop as it was %v, want %v and false", c.name, fast.Scalar, slow.Scalar, c.scalar)
		}
	}
}
