package own

import (
	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
	"github.com/anicoll/alloy/lang/types"
)

// Func values that are owned and stored never borrow (SPEC 6). The checker
// rejects the obvious cases; this makes it hold on every path, whatever the
// value went through (replace, swaps, reassignment in a loop). Because of it a
// callee may keep what it was given with own wherever it likes: an owned
// parameter without a reference type starts with no loans.

// ownsFuncs reports a value that can carry borrows only inside func values.
func ownsFuncs(t *types.Type) bool {
	return t != nil && t.Kind != types.Ref && t.Kind != types.RawPtr && t.HoldsBorrow() && !hasRef(t)
}

// dropsLoans reports a container whose loans the analysis doesn't follow.
func dropsLoans(t *types.Type) bool {
	return (t.Kind == types.Struct || t.Kind == types.Enum) && !t.HoldsBorrow()
}

// intoStorage reports whether writing to p puts the value where its loans
// would be lost.
func (b *borrows) intoStorage(p mir.Place) bool {
	t := b.f.Locals[p.Local].Type
	for _, j := range p.Proj {
		for t.Kind == types.Ref {
			t = t.Elem
		}
		if j.Kind == mir.ProjDeref {
			t = j.Type
			continue
		}
		if dropsLoans(t) {
			return true
		}
		t = j.Type
	}
	return false
}

func (b *borrows) keeps(s *lstate, o *mir.Operand, pos ast.Pos) {
	if !ownsFuncs(b.opType(o)) {
		return
	}
	if set := b.operand(s, o); set != nil && !set.Empty() {
		b.report(pos, "cannot store or give away a closure that borrows",
			"write own func(..) to move what it uses into the closure")
	}
}

// contents returns the loans of the func values an argument gives access to,
// as opposed to the borrow of the argument itself: stored funcs never borrow,
// so only a local variable or tuple can hand one on.
func (b *borrows) contents(s *lstate, o *mir.Operand) flow.Bits {
	set := b.operand(s, o)
	if set == nil {
		return nil
	}
	if t := b.opType(o); t == nil || t.Kind != types.Ref && t.Kind != types.RawPtr {
		return set
	}
	out := b.set()
	seen := map[int]bool{}
	var walk func(set flow.Bits)
	walk = func(set flow.Bits) {
		set.Each(func(i int) {
			l := &b.loans[i]
			if seen[i] || l.param >= 0 {
				return
			}
			seen[i] = true
			held := s.of[l.place.Local]
			switch {
			case held == nil:
			case b.throughRef(l.place, 0):
				walk(held)
			default:
				out.Or(held)
			}
		})
	}
	walk(set)
	return out
}
