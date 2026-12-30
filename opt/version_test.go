package opt

import (
	"testing"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/mir"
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

// Checks of one list that differ by a constant share their guards. Those that
// differ by anything else keep their own, and no guard is made up.
func TestVersionImplied(t *testing.T) {
	const big = maxOffset + 1
	for _, c := range []struct {
		name string
		// xs[i], in every loop, and the checks beside it: xs[i + s*sign + c]
		more   []struct{ sign, c int64 }
		guards int // that go to the slow loop, but for those of xs[i] alone
	}{
		{"none", nil, 0},
		{"i+1", []struct{ sign, c int64 }{{0, 1}}, 1},                         // hi
		{"i-1 i+1", []struct{ sign, c int64 }{{0, -1}, {0, 1}}, 2},            // lo of i-1, hi of i+1
		{"i+1 i+2 i+3", []struct{ sign, c int64 }{{0, 1}, {0, 2}, {0, 3}}, 1}, // hi of i+3
		{"i+s i+s+1", []struct{ sign, c int64 }{{1, 0}, {1, 1}}, 2},           // lo and hi
		{"i-s i+s", []struct{ sign, c int64 }{{-1, 0}, {1, 0}}, 4},            // nothing shared
		{"i-1 i-s", []struct{ sign, c int64 }{{0, -1}, {-1, 0}}, 3},           // no hi for i-1
		{"i+big i-big", []struct{ sign, c int64 }{{0, big}, {0, -big}}, 4},    // too far apart
	} {
		l := build(0, 1, 0, func(l *loop) {
			it := l.intT
			cp := func(id mir.LocalID) mir.Operand {
				return mir.Operand{Kind: mir.OpCopy, Place: mir.L(id), Type: it}
			}
			put := func(x mir.Rvalue) mir.LocalID {
				id := l.f.NewLocal("", it, ast.Pos{})
				l.body.Stmts = append(l.body.Stmts, &mir.Assign{Dst: mir.L(id), X: x})
				return id
			}
			list := mir.L(l.xs).With(mir.Proj{Kind: mir.ProjDeref, Type: l.u.List(it)})
			s := l.f.NewLocal("s", it, ast.Pos{})
			// build adds a check of i+0, which shares both guards of this one.
			l.body.Stmts = append(l.body.Stmts, &mir.BoundsCheck{Idx: cp(l.i), Len: cp(put(&mir.Len{Place: list}))})
			for _, m := range c.more {
				at := l.i
				switch m.sign {
				case 1:
					at = put(&mir.Binary{Op: "+", X: cp(at), Y: cp(s)})
				case -1:
					at = put(&mir.Binary{Op: "-", X: cp(at), Y: cp(s)})
				}
				if m.c != 0 {
					at = put(&mir.Binary{Op: "+", X: cp(at), Y: k(it, m.c)})
				}
				l.body.Stmts = append(l.body.Stmts, &mir.BoundsCheck{Idx: cp(at), Len: cp(put(&mir.Len{Place: list}))})
			}
		})
		n := len(l.f.Blocks)
		fast, slow := versioned(l)
		if fast == nil {
			t.Fatalf("%s: copy not made", c.name)
		}
		guards := 0
		for _, b := range l.f.Blocks[n:] {
			if iff, ok := b.Term.(*mir.If); ok && !b.Loop && iff.Else == slow {
				guards++
			}
		}
		if guards -= 4; guards != c.guards { // the header, first <= last, the rounds, i < len
			t.Errorf("%s: %d more guards, want %d", c.name, guards, c.guards)
		}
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
