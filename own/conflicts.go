package own

import (
	"fmt"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/own/flow"
	"github.com/anicoll/alloy/types"
)

func discard() *diag.List { return &diag.List{} }

// overlap reports whether two places may share storage: distinct fields are
// apart, any two indices may be the same, variants share the payload area.
func overlap(a, b mir.Place) bool {
	if a.Local != b.Local {
		return false
	}
	for i := 0; i < len(a.Proj) && i < len(b.Proj); i++ {
		x, y := a.Proj[i], b.Proj[i]
		if x.Kind == mir.ProjField && y.Kind == mir.ProjField && x.N != y.N {
			return false
		}
		if x.Kind == mir.ProjVariant && y.Kind == mir.ProjVariant && x.V == y.V && x.N != y.N {
			return false
		}
	}
	return true
}

// clash reports whether accessing p this way is illegal while l is live.
func (b *borrows) clash(l *loan, p mir.Place, a flow.Acc) bool {
	if l.param >= 0 || l.view != nil || !overlap(l.place, p) {
		return false
	}
	switch a {
	case flow.Read, flow.Borrow:
		return l.mut
	case flow.Write, flow.Drop, flow.Dead:
		// Replacing or discarding a reference leaves its referent alone.
		return !l.past && !b.throughRef(l.place, len(p.Proj))
	}
	return true
}

func (b *borrows) checkAll(lv *liveness) {
	for _, bl := range b.g.Order {
		// liveAfter[i] holds the locals used after statement i.
		liveAfter := make([]flow.Bits, len(bl.Stmts)+1)
		live := lv.atEnd(bl)
		liveAfter[len(bl.Stmts)] = live.Clone()
		for i := len(bl.Stmts) - 1; i >= 0; i-- {
			liveAfter[i] = live.Clone()
			lv.step(live, bl.Stmts[i])
		}
		s := b.in[bl].clone()
		var last ast.Pos
		for i, st := range bl.Stmts {
			if p := flow.Pos(st); p.Line != 0 {
				last = p
			}
			b.checkStmt(lv, s, st, liveAfter[i], at{bl, i, last})
			b.apply(s, st)
		}
		if _, ok := bl.Term.(*mir.Return); ok {
			b.checkReturn(s, last)
		}
		flow.Term(bl.Term, func(p mir.Place, a flow.Acc, _ *mir.Operand) {
			b.access(s, liveAfter[len(bl.Stmts)], nil, p, a, at{bl, len(bl.Stmts), last})
		})
	}
}

type at struct {
	b   *mir.Block
	i   int
	pos ast.Pos
}

func (b *borrows) checkStmt(lv *liveness, s *lstate, st mir.Stmt, after flow.Bits, where at) {
	defs, _ := lv.defsUses(st)
	held := after.Clone()
	for _, d := range defs {
		held.Clear(int(d))
	}
	switch st := st.(type) {
	case *mir.Assign:
		// Loans carried by the other operands are live while this one is
		// evaluated.
		extra := b.set()
		if _, ok := st.X.(*mir.Aggregate); ok {
			or(extra, b.value(s, st))
		}
		flow.Stmt(st, func(p mir.Place, a flow.Acc, o *mir.Operand) {
			others := extra
			if i, ok := b.relent[o]; ok { // the loan this very operand makes
				others = extra.Clone()
				others.Clear(i)
			}
			b.access(s, held, others, p, a, where)
		})
		if i, ok := b.site[st]; ok && b.loans[i].view != nil {
			b.checkView(s, held, i, where)
		}
	case *mir.Call:
		b.checkCall(s, st, held, where)
	case *mir.Hold, *mir.Keep, *mir.Forget:
	default:
		if d, ok := st.(*mir.Drop); ok && b.gone[d] {
			return
		}
		flow.Stmt(st, func(p mir.Place, a flow.Acc, _ *mir.Operand) {
			if a == flow.Drop && !b.f.PlaceType(p).NeedsDrop() {
				return
			}
			if a == flow.Drop && len(p.Proj) == 0 && ends(where, p.Local) {
				a = flow.Dead // for the message
			}
			b.access(s, held, nil, p, a, where)
		})
	}
}

// ends reports a drop at the end of the scope of l, as opposed to one that makes
// room for another value.
func ends(w at, l mir.LocalID) bool {
	for _, s := range w.b.Stmts[w.i+1:] {
		switch s := s.(type) {
		case *mir.StorageDead:
			if s.Local == l {
				return true
			}
		case *mir.Assign:
			if s.Dst.Local == l {
				return false
			}
		}
	}
	return false
}

func (b *borrows) checkCall(s *lstate, c *mir.Call, held flow.Bits, where at) {
	ops := callOperands(c)
	sets := make([]flow.Bits, len(ops))
	for i, o := range ops {
		sets[i] = b.operand(s, o)
	}
	for i := range ops {
		others := b.set()
		for j, set := range sets {
			if j != i {
				or(others, set)
			}
		}
		flow.Operand(ops[i], func(p mir.Place, a flow.Acc, _ *mir.Operand) {
			b.access(s, held, others, p, a, where)
		})
		if sets[i] == nil {
			continue
		}
		// Two arguments must not give the callee conflicting access. A loan
		// both inherited from the same source is not a conflict.
		sets[i].Each(func(x int) {
			l := &b.loans[x]
			for j := i + 1; j < len(ops); j++ {
				if sets[j] == nil {
					continue
				}
				sets[j].Each(func(y int) {
					m := &b.loans[y]
					if x != y && l.param < 0 && m.param < 0 && l.view == m.view && (l.mut || m.mut) && overlap(l.place, m.place) {
						name := placeName(b.f, l.place)
						b.report(where.pos, fmt.Sprintf("cannot pass %q twice to one call when the call may change it", name),
							"pass a copy made with .clone() for one of them")
					}
				})
			}
		})
		// A reserved (two-phase) borrow becomes exclusive now.
		sets[i].Each(func(x int) {
			l := &b.loans[x]
			if l.temp != 0 && ops[i].Kind != mir.OpConst && ops[i].Place.Local == l.temp {
				b.access(s, held, others, l.place, flow.BorrowMut, where)
			}
		})
	}
	flow.Stmt(&mir.Call{Dst: c.Dst}, func(p mir.Place, a flow.Acc, _ *mir.Operand) {
		b.access(s, held, nil, p, a, where)
	})
}

// access reports a loan that is still needed and forbids touching p.
func (b *borrows) access(s *lstate, held, extra flow.Bits, p mir.Place, a flow.Acc, where at) {
	check := func(set flow.Bits, holder int) bool {
		bad := -1
		set.Each(func(i int) {
			l := &b.loans[i]
			if bad >= 0 || !b.clash(l, p, a) {
				return
			}
			// Reserved borrows allow reading until the call activates them.
			if l.temp != 0 && int(l.temp) == holder && (a == flow.Read || a == flow.Borrow) {
				return
			}
			bad = i
		})
		if bad >= 0 {
			b.conflict(&b.loans[bad], holder, p, a, where)
		}
		return bad >= 0
	}
	done := false
	// Prefer a named holder for the message.
	for _, named := range []bool{true, false} {
		held.Each(func(h int) {
			// A raw pointer only says where borrows go (refPointee); it
			// forbids nothing.
			if !done && h < len(s.of) && s.of[h] != nil && (b.f.Locals[h].Name != "" || h == 0) == named && !refPointee(b.f.Locals[h].Type) {
				done = check(s.of[h], h)
			}
		})
	}
	// What was stored behind a parameter is there after the function returns.
	for p := 1; p <= b.f.NParams && !done; p++ {
		if set := b.beyond(s, p); set != nil {
			b.keeper = p
			done = check(set, p)
			b.keeper = 0
		}
	}
	if !done && extra != nil {
		check(extra, -1)
	}
}

func (b *borrows) conflict(l *loan, holder int, p mir.Place, a flow.Acc, where at) {
	src := placeName(b.f, l.place)
	name := placeName(b.f, p)
	if name == "this value" {
		name = src
	}
	ref, later := "an earlier borrow", ""
	if holder == 0 {
		if a == flow.Dead || a == flow.Drop || a == flow.Move {
			b.returnsLocal(l, where.pos)
			return
		}
		ref = "the return value"
	} else if holder > 0 {
		if n := b.f.Locals[holder].Name; n == "a deferred call" {
			ref = n
		} else if n != "" {
			ref = fmt.Sprintf("%q", n)
		}
		if u := b.laterUse(where, mir.LocalID(holder)); u.Line != 0 {
			later = fmt.Sprintf(" and is used again on line %d", u.Line)
		}
		switch n := b.f.Locals[holder].Name; {
		case b.sticky[holder] && n == "scope":
			ref = "a running task"
		case b.sticky[holder] && n == "defers.hold":
			ref = "a deferred call"
		}
	}
	if a == flow.Dead {
		help := fmt.Sprintf("declare %q further out, or store a copy made with .clone()", src)
		if ref == "a running task" {
			help = fmt.Sprintf("write go own func() { .. }() to move %q into the task, or declare it further out", src)
		}
		b.report(l.pos, fmt.Sprintf("%q does not live long enough: %s still refers to it after it is gone", src, ref), help)
		return
	}
	if holder > 0 && b.sticky[holder] && strings.HasPrefix(b.f.Locals[holder].Name, "defers.copy") && a != flow.Read {
		advice := "it is in a loop: copy the value in the loop body for the func to read, or write own func if the value at the defer is wanted"
		if b.f.Locals[holder].Name == "defers.copy.outside" {
			advice = "this function has a defer in a loop: move the loop into a function of its own, or write own func if the value at the defer is wanted"
		}
		b.onLine(where.pos, fmt.Sprintf("cannot change %q after a deferred func copied it: the call would not see the change", name),
			fmt.Sprintf("the func deferred on line %d reads %q when the function returns, from a copy made at the defer; %s", l.pos.Line, src, advice))
		return
	}
	var msg string
	switch {
	case a == flow.Move:
		msg = fmt.Sprintf("cannot move %q while %s still refers to it", name, ref)
	case a == flow.Read || a == flow.Borrow:
		msg = fmt.Sprintf("cannot use %q while %s has exclusive access to it", name, ref)
	default:
		msg = fmt.Sprintf("cannot change %q while %s still refers to it", name, ref)
	}
	help := fmt.Sprintf("%s borrows %q on line %d%s; finish using it before this, or copy with .clone()",
		ref, src, l.pos.Line, later)
	for i := range b.loans {
		if &b.loans[i] == l && b.why[i] != "" {
			help += "\n    note: " + b.why[i]
		}
	}
	if b.keeper > 0 {
		help = fmt.Sprintf("%s got a borrow of %q on line %d and keeps it when this function returns; store a copy made with .clone()", ref, src, l.pos.Line)
	}
	if ref == "a running task" {
		help = fmt.Sprintf("a running task borrows %q until its scope ends; move it into the task with go own func() { .. }(), give the task a copy, share it through an Atomic, Mutex or channel, or use it after a scope { } around the go statement", src)
	}
	b.report(where.pos, msg, help)
}

// onLine reports once for a line what passing a variable to a mut parameter
// would say twice, as it both borrows and changes it.
func (b *borrows) onLine(pos ast.Pos, msg, help string) {
	key := fmt.Sprintf("line %s:%d:%s", pos.File, pos.Line, msg)
	if !b.seen[key] {
		b.seen[key] = true
		b.report(pos, msg, help)
	}
}

// checkView: the slot of loan i is about to be filled again, so nothing may
// still refer to the view that an earlier round of a loop put there.
func (b *borrows) checkView(s *lstate, held flow.Bits, i int, where at) {
	held.Each(func(h int) {
		if h < len(s.of) && s.of[h] != nil && s.of[h].Has(i) {
			ref := "an earlier borrow"
			if n := b.f.Locals[h].Name; n != "" {
				ref = fmt.Sprintf("%q", n)
			}
			if b.sticky[h] {
				ref = "a task or deferred call"
			}
			b.report(where.pos, fmt.Sprintf("cannot lend another value as an interface here while %s still refers to the one from the round of the loop before", ref),
				"store owned interface values instead of borrows")
		}
	})
}

// laterUse finds where holder is next used after the statement at w.
func (b *borrows) laterUse(w at, holder mir.LocalID) ast.Pos {
	type item struct {
		b *mir.Block
		i int
	}
	work := []item{{w.b, w.i + 1}}
	seen := map[*mir.Block]bool{}
	for len(work) > 0 {
		it := work[0]
		work = work[1:]
		var last ast.Pos
		for i := it.i; i < len(it.b.Stmts); i++ {
			st := it.b.Stmts[i]
			if p := flow.Pos(st); p.Line != 0 {
				last = p
			}
			used := false
			if k, ok := st.(*mir.Keep); ok && k.Local == holder {
				used = true
			}
			flow.Stmt(st, func(p mir.Place, a flow.Acc, _ *mir.Operand) {
				if p.Local == holder && a != flow.Dead && a != flow.Drop && !(a == flow.Write && len(p.Proj) == 0) {
					used = true
				}
			})
			if used && last.Line != 0 {
				return last
			}
		}
		for _, n := range mir.Succs(it.b.Term) {
			if !seen[n] {
				seen[n] = true
				work = append(work, item{n, 0})
			}
		}
	}
	return ast.Pos{}
}

func (b *borrows) returnsLocal(l *loan, pos ast.Pos) {
	name := placeName(b.f, mir.L(l.place.Local))
	what := fmt.Sprintf("local variable %q", name)
	if name == "this value" {
		what = "a temporary value"
	}
	b.report(pos, "cannot return a reference to "+what,
		"the value is gone when the function returns; return it by value, or a copy made with .clone()")
}

// checkReturn: the result may only borrow from what the parameters borrow.
func (b *borrows) checkReturn(s *lstate, pos ast.Pos) {
	if b.f.Locals[0].Type.Kind == types.Void || !b.holds[0] {
		return
	}
	view := false
	s.of[0].Each(func(i int) {
		l := &b.loans[i]
		if view {
			return
		}
		if view = l.view != nil; view {
			b.report(l.pos, "cannot return this borrow: it is an interface view of the value, made in this function",
				"return the concrete type, or an owned interface value")
			return
		}
		if l.param < 0 && !b.far(l) {
			b.returnsLocal(l, pos)
		}
	})
}

func (c *checker) checkBorrows() {
	if len(c.g.Order) == 0 {
		return
	}
	b := newBorrows(c)
	b.checkLent()
	b.solve()
	b.checkAll(solveLiveness(c.f, c.g, c.gone))
}
