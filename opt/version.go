package opt

import (
	"slices"

	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/own/flow"
	"github.com/anicoll/alloy/types"
)

// version gives an innermost counted loop a second copy without the bounds
// checks that a test in front of the loop can answer for all rounds at once:
//
//	test:  the header's statements; if the loop runs at all, go to range
//	range: is every index of every round inside its list? Then go to fast
//	fast:  the loop without those checks
//	slow:  the loop as it was, which panics where it must
//
// The loop has a counter i, changed only by i += c at the end of a round, and
// a header test `i + k < r` (or <=, or > and >= counting down). k, r and the
// lengths don't change in the loop. An index has the form s*i + a.
//
// With first and last the counter's smallest and largest value in the body,
// the range test is
//
//	0 <= first <= last <= big
//	s*first + a >= 0, and s*last + a < len as unsigned numbers
//
// Sound because s*(last-first) stays below 1<<63, so the wrapping sum
// s*i + a, seen as an unsigned number, goes from a value below 1<<63 to
// s*last + a without passing 1<<64: every index lies between the two. And i
// never leaves [first, last] in the body: i + c can't wrap below big + c, and
// the header's own sum can't wrap where i has just passed last, because r is
// tested to be at most big (at least -big counting down) too. The range test
// computes only on numbers, so it can't fail or read anything the header's
// first run hasn't checked.
func version(u *types.Universe, f *mir.Func) {
	done := map[*mir.Block]bool{}
	for {
		g := flow.NewGraph(f)
		var next *mir.Block
		for _, b := range g.Order {
			if b.Loop && !done[b] {
				next = b
				break
			}
		}
		if next == nil {
			return
		}
		done[next] = true
		l := naturalLoop(g, next)
		if l == nil || slices.ContainsFunc(l.blocks, func(b *mir.Block) bool { return b != next && b.Loop }) {
			continue
		}
		v := &versioner{h: &hoister{u: u, f: f, l: l}, f: f, u: u}
		if fast := v.run(); fast != nil {
			done[fast] = true
		}
	}
}

const (
	maxVersionStmts  = 160
	minRounds        = 3 // less one
	maxVersionChecks = 16
	shortArray       = 32
	bigCount         = int64(1) << 62 // bound of a counter used as it is
	bigScaled        = int64(1) << 31 // bound of a counter, and of its factor, in s*i
	bigStep          = int64(1) << 31
)

type versioner struct {
	h       *hoister
	f       *mir.Func
	u       *types.Universe
	i       mir.LocalID // the counter
	step    int64
	late    map[mir.LocalID]bool // set after i changed, in the same round
	inHead  map[mir.LocalID]bool // set in the header
	fresh   map[mir.LocalID]mir.LocalID
	out     *mir.Block
	slow    *mir.Block
	guards  []rangeGuard
	rows    map[string]mir.LocalID // borrows made in the range test, by the place they are of
	checked map[string]bool        // elements the range test has compared with their list
}

// linear is scale*i + the sum of terms. No scale: i is not part of it.
type linear struct {
	scale *mir.Operand
	terms []linearTerm
}

type linearTerm struct {
	neg bool
	o   mir.Operand // a constant, or a local that is stable
}

type rangeCheck struct {
	at  linear
	n   mir.Operand
	end bool // the index may equal n
}

func isInt64(t *types.Type) bool { return t != nil && t.IsInt() && t.IsSigned() && t.Bits() == 64 }

func (v *versioner) run() *mir.Block {
	l := v.h.l
	test, ok := l.head.Term.(*mir.If)
	if !ok || !l.in[test.Then] || l.in[test.Else] || test.Cond.Kind == mir.OpConst || len(test.Cond.Place.Proj) != 0 {
		return nil
	}
	size, any := 0, false
	for _, b := range l.blocks {
		size += len(b.Stmts)
		for _, s := range b.Stmts {
			_, c := s.(*mir.BoundsCheck)
			any = any || c
		}
	}
	if !any || size > maxVersionStmts || v.leaves() || !v.h.survey() {
		return nil
	}
	v.inHead, v.fresh, v.rows = map[mir.LocalID]bool{}, map[mir.LocalID]mir.LocalID{}, map[string]mir.LocalID{}
	v.checked = map[string]bool{}
	for _, s := range l.head.Stmts {
		if a, ok := s.(*mir.Assign); ok && len(a.Dst.Proj) == 0 {
			v.inHead[a.Dst.Local] = true
		}
	}
	cond, ok := v.h.src[test.Cond.Place.Local].(*mir.Binary)
	if !ok || !v.inHead[test.Cond.Place.Local] || !isInt64(cond.X.Type) || !isInt64(cond.Y.Type) || !v.counter(cond) {
		return nil
	}
	// left: i + k. right: r, without i.
	op := cond.Op
	left, ok1 := v.side(cond.X)
	right, ok2 := v.side(cond.Y)
	if !ok1 || !ok2 {
		return nil
	}
	if left.scale == nil {
		left, right = right, left
		op = map[string]string{"<": ">", "<=": ">=", ">": "<", ">=": "<="}[op]
	}
	if left.scale == nil || right.scale != nil || !isOne(left.scale) {
		return nil
	}
	if up := op == "<" || op == "<="; !up && op != ">" && op != ">=" || up != (v.step > 0) {
		return nil
	}

	// The checks one test can answer.
	var checks []rangeCheck
	drop := map[mir.Stmt]bool{}
	for _, b := range l.blocks {
		for _, s := range b.Stmts {
			c, ok := s.(*mir.BoundsCheck)
			if !ok || !v.stable(c.Len, 0) {
				continue
			}
			at, ok := v.form(c.Idx, 0)
			if !ok {
				continue
			}
			if b == l.head {
				// The test block has just run it.
				if at.scale == nil {
					drop[s] = true
				}
				continue
			}
			drop[s] = true
			r := rangeCheck{at, c.Len, c.Slice}
			if !slices.ContainsFunc(checks, func(q rangeCheck) bool { return v.sameCheck(q, r) }) {
				checks = append(checks, r)
			}
		}
	}
	if len(checks) == 0 || len(checks) > maxVersionChecks {
		return nil
	}
	// An array of a few elements bounds the rounds: the copy would be left soon,
	// and vectors of just written elements stall the processor.
	for _, c := range checks {
		if n, ok := c.n.Const.(int64); ok && c.n.Kind == mir.OpConst && c.at.scale != nil && n <= shortArray {
			return nil
		}
	}

	// Locals that live only inside the loop get names of their own in the copy.
	outside := map[mir.LocalID]bool{}
	for i := 0; i <= v.f.NParams; i++ {
		outside[mir.LocalID(i)] = true
	}
	for _, b := range v.f.Blocks {
		if !l.in[b] {
			mentioned(b, func(x mir.LocalID) { outside[x] = true })
		}
	}
	mine := map[mir.LocalID]mir.LocalID{}
	var order []mir.LocalID
	for _, b := range l.blocks {
		mentioned(b, func(x mir.LocalID) {
			if _, ok := mine[x]; !ok && !outside[x] {
				mine[x] = 0
				order = append(order, x)
			}
		})
	}
	for x, r := range v.h.src {
		if _, ref := r.(*mir.Ref); ref && v.h.assigned[x] && outside[x] {
			return nil // codegen looks up what a borrow set once is of
		}
	}
	nlocals, nblocks := len(v.f.Locals), len(v.f.Blocks)
	first := v.f.NewBlock()
	if !v.copyHeader(first, l.head) {
		v.f.Locals, v.f.Blocks = v.f.Locals[:nlocals], v.f.Blocks[:nblocks]
		return nil
	}
	for _, x := range order {
		o := v.f.Locals[x]
		mine[x] = v.f.NewLocal(o.Name, o.Type, o.Pos)
	}

	rng := v.f.NewBlock()
	first.Term = &mir.If{Cond: v.name(test.Cond), Then: rng, Else: l.head, Likely: test.Likely}
	v.out, v.slow = rng, l.head
	// With a check left the copy isn't vectorised, so it pays from the first round.
	least := int64(minRounds)
	if slices.ContainsFunc(l.blocks, func(b *mir.Block) bool {
		return slices.ContainsFunc(b.Stmts, func(s mir.Stmt) bool { _, c := s.(*mir.BoundsCheck); return c && !drop[s] })
	}) {
		least = 0
	}
	v.rangeTest(op, left.terms, right, checks, least)

	// The copy.
	twin := map[*mir.Block]*mir.Block{}
	for _, b := range l.blocks {
		twin[b] = v.f.NewBlock()
	}
	ren := renamer{row: v.row, local: func(x mir.LocalID) mir.LocalID {
		if n, ok := mine[x]; ok {
			return n
		}
		return x
	}}
	to := func(b *mir.Block) *mir.Block {
		if t := twin[b]; t != nil {
			return t
		}
		return b
	}
	for _, b := range l.blocks {
		t := twin[b]
		t.Loop = b.Loop
		for _, s := range b.Stmts {
			if !drop[s] {
				t.Stmts = append(t.Stmts, copyStmt(s, ren))
			}
		}
		t.Term = copyTerm(b.Term, ren, to)
	}
	v.out.Term = &mir.Goto{To: twin[l.head]}
	// When a check that runs every round would fail, the loop is on its way to a
	// panic. One behind a condition may never run: then the loop as it was is as
	// likely as the copy.
	l.head.Slow = !slices.ContainsFunc(l.blocks, func(b *mir.Block) bool {
		return slices.ContainsFunc(b.Stmts, func(s mir.Stmt) bool { return drop[s] }) && !v.everyRound(b)
	})
	for _, p := range l.entries {
		p.Term = copyTerm(p.Term, renamer{local: func(x mir.LocalID) mir.LocalID { return x }}, func(b *mir.Block) *mir.Block {
			if b == l.head {
				return first
			}
			return b
		})
	}
	return twin[l.head]
}

// leaves: a round can end the loop, by a return, a break or a `?`. LLVM doesn't
// vectorise such a loop, so the copy would only save its checks, and it makes a
// small function too large to be inlined.
func (v *versioner) leaves() bool {
	l := v.h.l
	return slices.ContainsFunc(l.blocks, func(b *mir.Block) bool {
		return b != l.head && slices.ContainsFunc(mir.Succs(b.Term), func(s *mir.Block) bool { return !l.in[s] })
	})
}

// everyRound: no round gets back to the header without going through b.
func (v *versioner) everyRound(b *mir.Block) bool {
	l := v.h.l
	seen := map[*mir.Block]bool{b: true}
	work := []*mir.Block{}
	for _, p := range l.g.Preds[l.head] {
		if l.in[p] {
			work = append(work, p)
		}
	}
	for len(work) > 0 {
		p := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[p] {
			continue
		}
		if p == l.head {
			return b == l.head
		}
		seen[p] = true
		work = append(work, l.g.Preds[p]...)
	}
	return true
}

func isOne(o *mir.Operand) bool {
	n, ok := o.Const.(int64)
	return o.Kind == mir.OpConst && ok && n == 1
}

// counter finds i and its step, and what is set after the step.
func (v *versioner) counter(cond *mir.Binary) bool {
	l := v.h.l
	var latch *mir.Block
	for _, p := range v.h.l.g.Preds[l.head] {
		if l.in[p] {
			if latch != nil {
				return false
			}
			latch = p
		}
	}
	if latch == nil || latch == l.head {
		return false
	}
	if _, ok := latch.Term.(*mir.Goto); !ok {
		return false
	}
	// Candidates are what the test depends on.
	var cands []mir.LocalID
	var walk func(o mir.Operand, depth int)
	walk = func(o mir.Operand, depth int) {
		if o.Kind == mir.OpConst || len(o.Place.Proj) != 0 || depth > 8 {
			return
		}
		x := o.Place.Local
		if !v.h.assigned[x] {
			return
		}
		switch r := v.h.src[x].(type) {
		case *mir.Use:
			walk(r.X, depth+1)
		case *mir.Binary:
			walk(r.X, depth+1)
			walk(r.Y, depth+1)
		case nil:
			if !slices.Contains(cands, x) {
				cands = append(cands, x)
			}
		}
	}
	walk(cond.X, 0)
	walk(cond.Y, 0)
	if len(cands) != 1 {
		return false
	}
	i := cands[0]
	if !isInt64(v.f.Locals[i].Type) || v.h.exposed[i] || int(i) <= v.f.NParams {
		return false
	}
	at := -1
	for n, s := range latch.Stmts {
		a, ok := s.(*mir.Assign)
		if !ok || len(a.Dst.Proj) != 0 || a.Dst.Local != i {
			continue
		}
		b, ok := a.X.(*mir.Binary)
		if !ok || b.X.Kind == mir.OpConst || len(b.X.Place.Proj) != 0 || b.X.Place.Local != i || b.Y.Kind != mir.OpConst {
			return false
		}
		c, ok := b.Y.Const.(int64)
		if !ok || c <= -bigStep || c >= bigStep || c == 0 {
			return false
		}
		switch b.Op {
		case "+":
			v.step = c
		case "-":
			v.step = -c
		default:
			return false
		}
		at = n
	}
	if at < 0 {
		return false
	}
	changes := 0
	for _, b := range v.f.Blocks {
		for _, s := range b.Stmts {
			flow.Stmt(s, func(p mir.Place, a flow.Acc, _ *mir.Operand) {
				if p.Local == i && (a == flow.BorrowMut || l.in[b] && a != flow.Read && a != flow.Borrow) {
					changes++
				}
			})
		}
	}
	if changes != 1 {
		return false
	}
	v.i, v.late = i, map[mir.LocalID]bool{}
	for _, s := range latch.Stmts[at+1:] {
		switch s := s.(type) {
		case *mir.StorageDead, *mir.Forget, *mir.Keep:
		case *mir.Assign:
			if len(s.Dst.Proj) != 0 {
				return false
			}
			v.late[s.Dst.Local] = true
		default:
			return false
		}
	}
	return true
}

// side is form for one side of the header's test, which may read an element:
// the header has just checked its index.
func (v *versioner) side(o mir.Operand) (linear, bool) {
	if o.Kind != mir.OpConst && len(o.Place.Proj) != 0 && isInt64(o.Type) && v.stableIn(true, o, 0) {
		return linear{terms: []linearTerm{{o: o}}}, true
	}
	return v.form(o, 0)
}

// form writes o as scale*i + terms, for a round before the counter changes.
func (v *versioner) form(o mir.Operand, depth int) (linear, bool) {
	none := linear{}
	if depth > 8 || !isInt64(o.Type) {
		return none, false
	}
	if o.Kind == mir.OpConst {
		if _, ok := o.Const.(int64); !ok {
			return none, false
		}
		return linear{terms: []linearTerm{{o: o}}}, true
	}
	x := o.Place.Local
	if x == v.i && len(o.Place.Proj) == 0 {
		return linear{scale: v.k(1)}, true
	}
	if v.stable(o, 0) {
		return linear{terms: []linearTerm{{o: o}}}, true
	}
	if len(o.Place.Proj) != 0 {
		return none, false
	}
	if v.late[x] || v.h.exposed[x] || !v.h.assigned[x] {
		return none, false
	}
	switch r := v.h.src[x].(type) {
	case *mir.Use:
		return v.form(r.X, depth+1)
	case *mir.Binary:
		switch r.Op {
		case "+", "-":
			a, ok1 := v.form(r.X, depth+1)
			b, ok2 := v.form(r.Y, depth+1)
			if !ok1 || !ok2 || b.scale != nil && (a.scale != nil || r.Op == "-") {
				return none, false
			}
			res := linear{scale: a.scale, terms: slices.Clone(a.terms)}
			if b.scale != nil {
				res.scale = b.scale
			}
			for _, t := range b.terms {
				t.neg = t.neg != (r.Op == "-")
				res.terms = append(res.terms, t)
			}
			return res, true
		case "*":
			// Only i itself times something: s*i.
			for _, p := range [][2]mir.Operand{{r.X, r.Y}, {r.Y, r.X}} {
				a, ok := v.form(p[0], depth+1)
				if ok && a.scale != nil && isOne(a.scale) && len(a.terms) == 0 && v.stable(p[1], 0) && isInt64(p[1].Type) {
					s := p[1]
					return linear{scale: &s}, true
				}
			}
		}
	}
	return none, false
}

// stable: o has one value in all rounds, and the range test can compute it.
func (v *versioner) stable(o mir.Operand, depth int) bool { return v.stableIn(false, o, depth) }

// stableIn does that for an operand of a statement in the header, if head is set.
func (v *versioner) stableIn(head bool, o mir.Operand, depth int) bool {
	if o.Kind == mir.OpConst {
		return true
	}
	x := o.Place.Local
	if len(o.Place.Proj) != 0 {
		// An element may only be read once its index was checked. Fields are
		// there as long as what holds them.
		at := slices.ContainsFunc(o.Place.Proj, func(j mir.Proj) bool { return j.Kind == mir.ProjIndex })
		return (head || !at) && depth <= 8 && v.unchanged(o.Place, depth)
	}
	if depth > 8 || v.h.exposed[x] || !v.f.Locals[x].Type.IsInt() {
		return false
	}
	if !v.h.assigned[x] {
		return true
	}
	if v.late[x] || x == v.i {
		return false
	}
	switch r := v.h.src[x].(type) {
	case *mir.Use:
		return v.stableIn(v.inHead[x], r.X, depth+1)
	case *mir.Cast:
		return r.X.Type != nil && r.X.Type.IsInt() && v.stableIn(v.inHead[x], r.X, depth+1)
	case *mir.Binary:
		switch r.Op {
		case "+", "-", "*", "&", "|", "^": // not / and %: the range test must not trap
			return v.stableIn(v.inHead[x], r.X, depth+1) && v.stableIn(v.inHead[x], r.Y, depth+1)
		}
	case *mir.Len:
		return v.steadyList(v.h.resolve(r.Place), depth)
	}
	return false
}

// steadyList: the list at p is the same in every round, and the range test can
// find it.
func (v *versioner) steadyList(p mir.Place, depth int) bool {
	if v.h.assigned[p.Local] || !v.h.invariant(p) {
		return false
	}
	for _, j := range p.Proj {
		if j.Kind == mir.ProjVariant || j.Kind == mir.ProjIndex && (!isInt64(j.Idx.Type) || !v.stable(j.Idx, depth+1)) {
			return false
		}
	}
	return true
}

// unchanged: the number at p, read in the header, is the same in every round.
// As in invariant, nobody but the loop's own statements can change it.
func (v *versioner) unchanged(p mir.Place, depth int) bool {
	t := v.f.Locals[p.Local].Type
	for _, j := range p.Proj {
		if j.Kind == mir.ProjDeref && t.Kind != types.Ref && t.Kind != types.Box || j.Kind == mir.ProjVariant ||
			j.Kind == mir.ProjIndex && !v.stable(j.Idx, depth+1) {
			return false
		}
		t = j.Type
	}
	if !t.IsInt() || v.h.assigned[p.Local] {
		return false
	}
	q := v.h.resolve(p)
	if v.h.exposed[p.Local] || v.h.exposed[q.Local] {
		return false
	}
	for _, w := range v.h.touched {
		if meet(w, p) || meet(w, q) {
			return false
		}
	}
	return true
}

func (v *versioner) sameCheck(a, b rangeCheck) bool {
	same := func(x, y mir.Operand) bool {
		if x.Kind != mir.OpConst && y.Kind != mir.OpConst && len(x.Place.Proj)+len(y.Place.Proj) == 0 {
			// Each access has a temporary of its own for the length.
			p, ok1 := v.h.src[x.Place.Local].(*mir.Len)
			q, ok2 := v.h.src[y.Place.Local].(*mir.Len)
			if ok1 && ok2 && v.h.assigned[x.Place.Local] && v.h.assigned[y.Place.Local] {
				return key(v.h.resolve(p.Place)) == key(v.h.resolve(q.Place))
			}
		}
		if x.Kind == mir.OpConst || y.Kind == mir.OpConst {
			return x.Kind == y.Kind && x.Const == y.Const
		}
		return key(x.Place) == key(y.Place)
	}
	if a.end != b.end || (a.at.scale == nil) != (b.at.scale == nil) || a.at.scale != nil && !same(*a.at.scale, *b.at.scale) || !same(a.n, b.n) {
		return false
	}
	return slices.EqualFunc(a.at.terms, b.at.terms, func(x, y linearTerm) bool { return x.neg == y.neg && same(x.o, y.o) })
}

// ---- the test ----

// copyHeader puts the header's statements into to, on fresh locals.
func (v *versioner) copyHeader(to, head *mir.Block) bool {
	ren := renamer{local: func(x mir.LocalID) mir.LocalID {
		if n, ok := v.fresh[x]; ok {
			return n
		}
		return x
	}}
	for _, s := range head.Stmts {
		ok := true
		flow.Stmt(s, func(p mir.Place, a flow.Acc, _ *mir.Operand) {
			if a == flow.BorrowMut || a == flow.Drop || a == flow.Move && v.f.PlaceType(p).Kind != types.Ref {
				ok = false
			}
		})
		if !ok {
			return false
		}
		switch s := s.(type) {
		case *mir.StorageDead, *mir.Keep:
		case *mir.BoundsCheck, *mir.NonZero:
			to.Stmts = append(to.Stmts, copyStmt(s, ren))
		case *mir.Assign:
			if len(s.Dst.Proj) != 0 {
				return false
			}
			switch r := s.X.(type) {
			case *mir.Use, *mir.Unary, *mir.Binary, *mir.Cast, *mir.Ref, *mir.Len, *mir.Discr:
			case *mir.Intrinsic:
				if !pureOp(r.Op) {
					return false
				}
			default:
				return false
			}
			c := copyStmt(s, ren).(*mir.Assign)
			old := v.f.Locals[s.Dst.Local]
			n := v.f.NewLocal("", old.Type, old.Pos)
			c.Dst = mir.L(n)
			v.fresh[s.Dst.Local] = n
			to.Stmts = append(to.Stmts, c)
		default:
			return false
		}
	}
	return true
}

func (v *versioner) k(n int64) *mir.Operand {
	return &mir.Operand{Kind: mir.OpConst, Type: v.u.Basic(types.Int64), Const: n}
}

func (v *versioner) name(o mir.Operand) mir.Operand {
	if o.Kind != mir.OpConst {
		if n, ok := v.fresh[o.Place.Local]; ok {
			o.Place = mir.L(n)
		}
	}
	return o
}

func (v *versioner) emit(x mir.Rvalue, t *types.Type) mir.Operand {
	n := v.f.NewLocal("", t, v.f.Pos)
	v.out.Stmts = append(v.out.Stmts, &mir.Assign{Dst: mir.L(n), X: x, Pos: v.f.Pos})
	return mir.Operand{Kind: mir.OpCopy, Place: mir.L(n), Type: t}
}

// value computes a stable operand in the range test.
func (v *versioner) value(o mir.Operand) mir.Operand {
	if o.Kind != mir.OpConst && len(o.Place.Proj) != 0 {
		o.Place.Proj = slices.Clone(o.Place.Proj)
		for i, j := range o.Place.Proj {
			if j.Kind == mir.ProjIndex {
				o.Place.Proj[i].Idx = v.value(j.Idx)
			}
		}
		return o
	}
	if o.Kind == mir.OpConst || !v.h.assigned[o.Place.Local] {
		return o
	}
	x := o.Place.Local
	if _, ok := v.fresh[x]; ok {
		return v.name(o)
	}
	var r mir.Rvalue
	switch s := v.h.src[x].(type) {
	case *mir.Use:
		r = &mir.Use{X: v.value(s.X)}
	case *mir.Cast:
		r = &mir.Cast{X: v.value(s.X), To: s.To}
	case *mir.Binary:
		r = &mir.Binary{Op: s.Op, X: v.value(s.X), Y: v.value(s.Y)}
	case *mir.Len:
		r = &mir.Len{Place: v.list(v.h.resolve(s.Place))}
	default:
		panic("opt: value of an unstable local")
	}
	n := v.emit(r, v.f.Locals[x].Type)
	v.fresh[x] = n.Place.Local
	return n
}

// list names a steady list in the range test. A row, c[i], is only looked at
// after i was compared with the length of c, and gets a name for the fast loop.
func (v *versioner) list(p mir.Place) mir.Place {
	rows := false
	at := mir.Place{Local: p.Local, Proj: slices.Clone(p.Proj)}
	t := v.f.Locals[p.Local].Type
	for i, j := range at.Proj {
		if j.Kind == mir.ProjIndex {
			rows = true
			done := key(mir.Place{Local: p.Local, Proj: p.Proj[:i+1]})
			if v.checked[done] {
				at.Proj[i].Idx = v.value(j.Idx)
				t = j.Type
				continue
			}
			v.checked[done] = true
			prefix := mir.Place{Local: p.Local, Proj: p.Proj[:i]}
			n := *v.k(t.Len)
			if t.Kind != types.Array {
				n = v.emit(&mir.Len{Place: v.list(prefix)}, v.u.Basic(types.Int64))
			}
			idx := v.value(j.Idx)
			at.Proj[i].Idx = idx
			v.need("<", v.unsigned(idx), v.unsigned(n))
		}
		t = j.Type
	}
	if !rows || !isList(t) {
		return at
	}
	k := key(p)
	r, ok := v.rows[k]
	if !ok {
		o := v.emit(&mir.Ref{Place: at}, v.u.Ref(t))
		r = o.Place.Local
		v.rows[k] = r
	}
	return mir.Place{Local: r, Proj: []mir.Proj{{Kind: mir.ProjDeref, Type: t}}}
}

// row rewrites a place of the loop to use the name of the row it is in.
func (v *versioner) row(p mir.Place) (r mir.Place, from int) {
	for n := len(p.Proj); n > 0; n-- {
		if !isList(p.Proj[n-1].Type) {
			continue
		}
		if l, ok := v.rows[key(v.h.resolve(mir.Place{Local: p.Local, Proj: p.Proj[:n]}))]; ok {
			return mir.Place{Local: l, Proj: append([]mir.Proj{{Kind: mir.ProjDeref, Type: p.Proj[n-1].Type}}, p.Proj[n:]...)}, 1
		}
	}
	return p, 0
}

func (v *versioner) binary(op string, a, b mir.Operand) mir.Operand {
	x, ok1 := a.Const.(int64)
	y, ok2 := b.Const.(int64)
	if a.Kind == mir.OpConst && b.Kind == mir.OpConst && ok1 && ok2 {
		switch op {
		case "+":
			return *v.k(x + y)
		case "-":
			return *v.k(x - y)
		}
	}
	if b.Kind == mir.OpConst && ok2 && y == 0 && (op == "+" || op == "-") {
		return a
	}
	if a.Kind == mir.OpConst && ok1 && x == 0 && op == "+" {
		return b
	}
	return v.emit(&mir.Binary{Op: op, X: a, Y: b}, v.u.Basic(types.Int64))
}

// sum adds terms to start, wrapping; neg subtracts them instead.
func (v *versioner) sum(start mir.Operand, terms []linearTerm, neg bool) mir.Operand {
	for _, t := range terms {
		op := "+"
		if t.neg != neg {
			op = "-"
		}
		start = v.binary(op, start, v.value(t.o))
	}
	return start
}

// need goes on only if a op b, else to the slow loop.
func (v *versioner) need(op string, a, b mir.Operand) { v.branch(op, a, b, 1) }

// guard computes a op b into the current block and keeps it for
// flushGuards, instead of branching at once. The comparisons of the
// range test are all computed in one block and branched on after, so
// the lengths they read stay in registers instead of being spilled
// across a chain of blocks, one load per iteration.
type rangeGuard struct {
	cond   mir.Operand
	likely int
}

func (v *versioner) guard(op string, a, b mir.Operand, likely int) {
	c := v.emit(&mir.Binary{Op: op, X: a, Y: b}, v.u.Basic(types.Bool))
	v.guards = append(v.guards, rangeGuard{c, likely})
}

// flushGuards branches on every collected guard, in order, to the slow
// loop on the first one that fails, and leaves v.out at the block that
// goes on.
func (v *versioner) flushGuards() {
	for _, g := range v.guards {
		next := v.f.NewBlock()
		v.out.Term = &mir.If{Cond: g.cond, Then: next, Else: v.slow, Likely: g.likely}
		v.out = next
	}
	v.guards = nil
}

func (v *versioner) branch(op string, a, b mir.Operand, likely int) {
	if a.Kind == mir.OpConst && b.Kind == mir.OpConst {
		x, ok1 := a.Const.(int64)
		y, ok2 := b.Const.(int64)
		if ok1 && ok2 && (op == "<=" && x <= y || op == ">=" && x >= y) {
			return
		}
	}
	c := v.emit(&mir.Binary{Op: op, X: a, Y: b}, v.u.Basic(types.Bool))
	next := v.f.NewBlock()
	v.out.Term = &mir.If{Cond: c, Then: next, Else: v.slow, Likely: likely}
	v.out = next
}

// isLen: n is the length of a list or an array.
func (v *versioner) isLen(n mir.Operand) bool {
	if n.Kind == mir.OpConst || len(n.Place.Proj) != 0 {
		return false
	}
	_, ok := v.h.src[n.Place.Local].(*mir.Len)
	return ok
}

func (v *versioner) unsigned(o mir.Operand) mir.Operand {
	t := v.u.Basic(types.Uint64)
	return v.emit(&mir.Cast{X: o, To: t}, t)
}

func (v *versioner) rangeTest(op string, k []linearTerm, right linear, checks []rangeCheck, least int64) {
	i := mir.Operand{Kind: mir.OpCopy, Place: mir.L(v.i), Type: v.f.Locals[v.i].Type}
	r := v.sum(*v.k(0), right.terms, false)
	edge := v.sum(r, k, true)
	var first, last mir.Operand
	switch op {
	case "<":
		first, last = i, v.binary("-", edge, *v.k(1))
	case "<=":
		first, last = i, edge
	case ">":
		first, last = v.binary("+", edge, *v.k(1)), i
	case ">=":
		first, last = edge, i
	}
	// Counting up to r or r-1, a check of i itself compares that with a length,
	// which is at most 1<<47 (maxListLen): then r can't be too big either.
	short := (op == "<" || op == "<=") && len(k) == 0 && slices.ContainsFunc(checks, func(c rangeCheck) bool {
		return c.at.scale != nil && isOne(c.at.scale) && len(c.at.terms) == 0 && v.isLen(c.n)
	})
	limit := bigCount
	for _, c := range checks {
		if c.at.scale != nil && !isOne(c.at.scale) {
			limit = bigScaled
		}
	}
	// The first batch bounds first and last, so that the products and sums
	// below can't wrap. Flush it before any of those is computed.
	switch {
	case short:
	case op == "<" || op == "<=":
		v.guard("<=", r, *v.k(bigCount), 1)
	default:
		v.guard(">=", r, *v.k(-bigCount), 1)
	}
	// One unsigned test, not two signed ones: it says the same as
	// 0 <= first <= last, because last is bounded below (by a length when
	// short, by limit otherwise), so a first below zero has a huge unsigned
	// value and fails it.
	v.guard("<=", v.unsigned(first), v.unsigned(last), 1)
	if !short || limit < bigCount {
		v.guard("<=", last, *v.k(limit), 1)
	}
	v.flushGuards()
	// For a few rounds the test costs more than it saves.
	if least > 0 {
		v.branch(">=", v.binary("-", last, first), *v.k(least * max(v.step, -v.step)), 0)
	}
	// Scale-1 checks against one list share a pair of guards. With every
	// term operand >= 0, first plus the smallest terms and last plus the
	// largest terms imply each member's own guards: constants take their
	// min and max, an operand its smallest and largest coefficient over
	// the members (0 when absent from one), so an operand in every member
	// with one sign keeps that sign in both extremes. The extremes may
	// reject what each member would pass; the slow loop keeps the order.
	groupOf := map[int][]int{} // first member -> all members
	grouped := map[int]bool{}  // members after the first
	{
		byLen := map[string][]int{}
		var keys []string
		for idx, c := range checks {
			if c.at.scale == nil || !isOne(c.at.scale) || c.end || c.n.Kind == mir.OpConst || len(c.n.Place.Proj) != 0 {
				continue
			}
			kn := "at:" + key(c.n.Place)
			if ln, ok := v.h.src[c.n.Place.Local].(*mir.Len); ok && v.h.assigned[c.n.Place.Local] {
				kn = "len:" + key(v.h.resolve(ln.Place))
			}
			ok := true
			for _, t := range c.at.terms {
				if t.o.Kind == mir.OpConst {
					if _, isInt := t.o.Const.(int64); !isInt {
						ok = false
					}
				}
			}
			if !ok {
				continue
			}
			if _, seen := byLen[kn]; !seen {
				keys = append(keys, kn)
			}
			byLen[kn] = append(byLen[kn], idx)
		}
		for _, kn := range keys {
			if m := byLen[kn]; len(m) > 1 {
				groupOf[m[0]] = m
				for _, idx := range m[1:] {
					grouped[idx] = true
				}
			}
		}
	}
	for idx, c := range checks {
		if grouped[idx] {
			continue
		}
		if m, isGroup := groupOf[idx]; isGroup {
			type span struct{ lo, hi int }
			constLo, constHi := int64(0), int64(0)
			per := make([]map[string]int, len(m))
			reps := map[string]mir.Operand{}
			var order []string
			anyTerms := false
			for n, mi := range m {
				mc := checks[mi]
				anyTerms = anyTerms || len(mc.at.terms) > 0
				sum, have := int64(0), map[string]int{}
				for _, t := range mc.at.terms {
					if t.o.Kind == mir.OpConst {
						if t.neg {
							sum -= t.o.Const.(int64)
						} else {
							sum += t.o.Const.(int64)
						}
						continue
					}
					kk := key(t.o.Place)
					if _, ok := reps[kk]; !ok {
						reps[kk] = t.o
						order = append(order, kk)
					}
					if t.neg {
						have[kk]--
					} else {
						have[kk]++
					}
				}
				per[n] = have
				if n == 0 || sum < constLo {
					constLo = sum
				}
				if n == 0 || sum > constHi {
					constHi = sum
				}
			}
			spans := map[string]span{}
			for _, kk := range order {
				lo, hi := per[0][kk], per[0][kk]
				for _, have := range per[1:] {
					lo = min(lo, have[kk])
					hi = max(hi, have[kk])
				}
				spans[kk] = span{lo, hi}
				if lo != 0 || hi != 0 {
					v.guard(">=", v.value(reps[kk]), *v.k(0), 1)
				}
			}
			extreme := func(lo bool) []linearTerm {
				var ts []linearTerm
				cn := constHi
				if lo {
					cn = constLo
				}
				if cn != 0 {
					neg := cn < 0
					if neg {
						cn = -cn
					}
					ts = append(ts, linearTerm{neg: neg, o: *v.k(cn)})
				}
				for _, kk := range order {
					cf := spans[kk].hi
					if lo {
						cf = spans[kk].lo
					}
					for ; cf > 0; cf-- {
						ts = append(ts, linearTerm{o: reps[kk]})
					}
					for ; cf < 0; cf++ {
						ts = append(ts, linearTerm{neg: true, o: reps[kk]})
					}
				}
				return ts
			}
			if anyTerms {
				v.guard(">=", v.sum(first, extreme(true), false), *v.k(0), 1)
			}
			v.guard("<", v.unsigned(v.sum(last, extreme(false), false)), v.unsigned(v.value(checks[m[0]].n)), 1)
			continue
		}
		lo, hi := *v.k(0), *v.k(0)
		if s := c.at.scale; s != nil {
			lo, hi = first, last
			if !isOne(s) {
				// The factor is checked before the products it makes.
				f := v.value(*s)
				v.need(">=", f, *v.k(0))
				v.need("<=", f, *v.k(bigScaled))
				lo, hi = v.binary("*", first, f), v.binary("*", last, f)
			}
			if !isOne(s) || len(c.at.terms) > 0 {
				v.guard(">=", v.sum(lo, c.at.terms, false), *v.k(0), 1)
			}
		}
		less := "<"
		if c.end {
			less = "<="
		}
		v.guard(less, v.unsigned(v.sum(hi, c.at.terms, false)), v.unsigned(v.value(c.n)), 1)
	}
	v.flushGuards()
}

// ---- copies ----

func mentioned(b *mir.Block, f func(mir.LocalID)) {
	visit := func(p mir.Place, _ flow.Acc, _ *mir.Operand) { f(p.Local) }
	for _, s := range b.Stmts {
		flow.Stmt(s, visit)
		switch s := s.(type) {
		case *mir.Forget:
			f(s.Local)
		case *mir.Keep:
			f(s.Local)
		case *mir.Hold:
			f(s.Holder)
			for i := range s.Args {
				flow.Operand(&s.Args[i], visit)
			}
		}
	}
	flow.Term(b.Term, visit)
}

// renamer copies MIR with other names for its locals. row, if set, first
// replaces a place; a result over 0 says that
// it did, and that the new local keeps its name.
type renamer struct {
	local func(mir.LocalID) mir.LocalID
	row   func(mir.Place) (mir.Place, int)
	// behind, if set, has for a borrow the place it is of: what the borrow points
	// to is named by that place instead.
	behind map[mir.LocalID]mir.Place
}

func (ren renamer) place(p mir.Place) mir.Place {
	if q, ok := ren.behind[p.Local]; ok {
		proj := slices.Clone(q.Proj)
		for _, j := range p.Proj[1:] { // the first is the borrow's deref
			if j.Kind == mir.ProjIndex {
				j.Idx = ren.operand(j.Idx)
			}
			proj = append(proj, j)
		}
		return mir.Place{Local: q.Local, Proj: proj}
	}
	from := 0
	if ren.row != nil {
		p, from = ren.row(p)
	}
	p.Proj = slices.Clone(p.Proj)
	if from == 0 {
		p.Local = ren.local(p.Local)
	}
	for i := range p.Proj {
		if p.Proj[i].Kind == mir.ProjIndex {
			p.Proj[i].Idx = ren.operand(p.Proj[i].Idx)
		}
	}
	return p
}

func (ren renamer) operand(o mir.Operand) mir.Operand {
	if o.Kind != mir.OpConst {
		o.Place = ren.place(o.Place)
	}
	return o
}

func (ren renamer) operands(os []mir.Operand) []mir.Operand {
	os = slices.Clone(os)
	for i := range os {
		os[i] = ren.operand(os[i])
	}
	return os
}

func (ren renamer) rvalue(x mir.Rvalue) mir.Rvalue {
	switch r := x.(type) {
	case *mir.Use:
		return &mir.Use{X: ren.operand(r.X)}
	case *mir.Unary:
		return &mir.Unary{Op: r.Op, X: ren.operand(r.X)}
	case *mir.Binary:
		return &mir.Binary{Op: r.Op, X: ren.operand(r.X), Y: ren.operand(r.Y)}
	case *mir.Cast:
		return &mir.Cast{X: ren.operand(r.X), To: r.To}
	case *mir.Ref:
		return &mir.Ref{Place: ren.place(r.Place), Mut: r.Mut}
	case *mir.Window:
		return &mir.Window{Place: ren.place(r.Place), Lo: ren.operand(r.Lo), Hi: ren.operand(r.Hi), Mut: r.Mut}
	case *mir.Aggregate:
		return &mir.Aggregate{Type: r.Type, V: r.V, Elems: ren.operands(r.Elems)}
	case *mir.Discr:
		return &mir.Discr{Place: ren.place(r.Place)}
	case *mir.Len:
		return &mir.Len{Place: ren.place(r.Place)}
	case *mir.FuncVal:
		c := *r
		c.Env = ren.operand(r.Env)
		return &c
	case *mir.Intrinsic:
		return &mir.Intrinsic{Op: r.Op, TArgs: r.TArgs, Args: ren.operands(r.Args), Type: r.Type}
	}
	panic("opt: unknown rvalue")
}

// copyStmt is a deep copy of s with its locals renamed.
func copyStmt(s mir.Stmt, ren renamer) mir.Stmt {
	switch s := s.(type) {
	case *mir.Assign:
		return &mir.Assign{Dst: ren.place(s.Dst), X: ren.rvalue(s.X), Pos: s.Pos}
	case *mir.Call:
		c := *s
		c.Dst, c.Args = ren.place(s.Dst), ren.operands(s.Args)
		if s.Ptr != nil {
			p := ren.operand(*s.Ptr)
			c.Ptr = &p
		}
		return &c
	case *mir.Drop:
		return &mir.Drop{Place: ren.place(s.Place), Pos: s.Pos}
	case *mir.Forget:
		return &mir.Forget{Local: ren.local(s.Local)}
	case *mir.StorageDead:
		return &mir.StorageDead{Local: ren.local(s.Local), Pos: s.Pos}
	case *mir.BoundsCheck:
		return &mir.BoundsCheck{Idx: ren.operand(s.Idx), Len: ren.operand(s.Len), Slice: s.Slice, Pos: s.Pos}
	case *mir.NonZero:
		return &mir.NonZero{X: ren.operand(s.X), Pos: s.Pos}
	case *mir.Hold:
		return &mir.Hold{Holder: ren.local(s.Holder), Args: ren.operands(s.Args), Pos: s.Pos}
	case *mir.Keep:
		return &mir.Keep{Local: ren.local(s.Local)}
	}
	panic("opt: unknown statement")
}

func copyTerm(t mir.Term, ren renamer, to func(*mir.Block) *mir.Block) mir.Term {
	switch t := t.(type) {
	case *mir.Goto:
		return &mir.Goto{To: to(t.To)}
	case *mir.If:
		return &mir.If{Cond: ren.operand(t.Cond), Then: to(t.Then), Else: to(t.Else), Likely: t.Likely}
	case *mir.Switch:
		c := &mir.Switch{X: ren.operand(t.X), Vals: t.Vals, To: slices.Clone(t.To)}
		for i := range c.To {
			c.To[i] = to(c.To[i])
		}
		if t.Default != nil {
			c.Default = to(t.Default)
		}
		return c
	case *mir.Panic:
		return &mir.Panic{Msg: ren.operand(t.Msg), Pos: t.Pos}
	}
	return t // Return, Unreachable
}
