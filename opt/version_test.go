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

// Scale-1 checks against one list share one pair of guards, plus a sign
// guard per term operand, instead of a lo and hi guard each. Members here:
// i+s-1, i+s-w, i+s+1 and the loop's own i+1, all against len(xs).
func TestVersionGroupedGuards(t *testing.T) {
	var w, s mir.LocalID
	l := build(0, 1, 1, func(l *loop) {
		it := l.intT
		cp := func(id mir.LocalID) mir.Operand {
			return mir.Operand{Kind: mir.OpCopy, Place: mir.L(id), Type: it}
		}
		list := mir.L(l.xs).With(mir.Proj{Kind: mir.ProjDeref, Type: l.u.List(it)})
		w = l.f.NewLocal("w", it, ast.Pos{})
		s = l.f.NewLocal("s", it, ast.Pos{})
		put := func(x mir.Rvalue) mir.LocalID {
			id := l.f.NewLocal("", it, ast.Pos{})
			l.body.Stmts = append(l.body.Stmts, &mir.Assign{Dst: mir.L(id), X: x})
			return id
		}
		check := func(idx mir.LocalID) {
			m := put(&mir.Len{Place: list})
			l.body.Stmts = append(l.body.Stmts, &mir.BoundsCheck{Idx: cp(idx), Len: cp(m)})
		}
		plus := func(a mir.LocalID, b mir.Operand) mir.LocalID {
			return put(&mir.Binary{Op: "+", X: cp(a), Y: b})
		}
		check(put(&mir.Binary{Op: "-", X: cp(plus(l.i, cp(s))), Y: k(it, 1)}))
		check(put(&mir.Binary{Op: "-", X: cp(plus(l.i, cp(s))), Y: cp(w)}))
		check(plus(plus(l.i, cp(s)), k(it, 1)))
	})
	before := checks(l.f)
	fast, slow := versioned(l)
	if fast == nil {
		t.Fatal("copy not made")
	}
	if got := checks(l.f); got != before {
		t.Errorf("%d checks, want the %d of the loop as it was", got, before)
	}
	// Guards branch to the slow loop: the header copy, the batch, the least
	// rounds, and the grouped sign, lo and hi guards.
	guards := 0
	defs := map[mir.LocalID]mir.Rvalue{}
	for _, b := range l.f.Blocks {
		for _, st := range b.Stmts {
			if a, ok := st.(*mir.Assign); ok {
				defs[a.Dst.Local] = a.X
			}
		}
	}
	for _, b := range l.f.Blocks[nBlocks(l):] {
		if b.Loop {
			continue
		}
		if iff, ok := b.Term.(*mir.If); ok && iff.Else == slow {
			guards++
		}
	}
	if guards != 9 {
		t.Errorf("%d guards to the slow loop, want 9 (ungrouped would be 13)", guards)
	}
	// The lo extreme ends in -w and the hi extreme in +s.
	extremes := map[string]bool{}
	for _, b := range l.f.Blocks {
		for _, st := range b.Stmts {
			a, ok := st.(*mir.Assign)
			if !ok {
				continue
			}
			cmp, ok := a.X.(*mir.Binary)
			if !ok {
				continue
			}
			y, isConst := cmp.Y.Const.(int64)
			if cmp.Op == "<" { // the hi guard compares unsigned casts
				y, isConst = 0, true
				if cast, ok := defs[cmp.X.Place.Local].(*mir.Cast); ok {
					cmp.X = cast.X
				}
			}
			if !isConst || y != 0 || cmp.X.Kind == mir.OpConst {
				continue
			}
			last, ok := defs[cmp.X.Place.Local].(*mir.Binary)
			if !ok || last.Y.Kind == mir.OpConst {
				continue
			}
			switch cmp.Op {
			case ">=":
				extremes["lo"] = last.Op == "-" && last.Y.Place.Local == w
			case "<":
				extremes["hi"] = last.Op == "+" && last.Y.Place.Local == s
			}
		}
	}
	if !extremes["lo"] || !extremes["hi"] {
		t.Errorf("extremes end in -w/+s: %v", extremes)
	}
}

func nBlocks(l *loop) int { return 4 } // entry, head, body, exit of build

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
