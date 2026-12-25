package opt

import (
	"testing"

	"github.com/anicoll/alloy/lang/mir"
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
