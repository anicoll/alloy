package opt

import (
	"slices"

	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
	"github.com/anicoll/alloy/lang/types"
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
	maxVersionChecks = 16
	bigCount         = int64(1) << 62 // bound of a counter used as it is
	bigScaled        = int64(1) << 31 // bound of a counter, and of its factor, in s*i
	bigStep          = int64(1) << 31
)

type versioner struct {
	h      *hoister
	f      *mir.Func
	u      *types.Universe
	i      mir.LocalID // the counter
	step   int64
	late   map[mir.LocalID]bool // set after i changed, in the same round
	inHead map[mir.LocalID]bool // set in the header
	fresh  map[mir.LocalID]mir.LocalID
	out    *mir.Block
	slow   *mir.Block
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
	if !any || size > maxVersionStmts || !v.h.survey() {
		return nil
	}
	v.inHead, v.fresh = map[mir.LocalID]bool{}, map[mir.LocalID]mir.LocalID{}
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
	left, ok1 := v.form(cond.X, 0)
	right, ok2 := v.form(cond.Y, 0)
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
			if !slices.ContainsFunc(checks, func(q rangeCheck) bool { return sameCheck(q, r) }) {
				checks = append(checks, r)
			}
		}
	}
	if len(checks) == 0 || len(checks) > maxVersionChecks {
		return nil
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
	v.rangeTest(op, left.terms, right, checks)

	// The copy.
	twin := map[*mir.Block]*mir.Block{}
	for _, b := range l.blocks {
		twin[b] = v.f.NewBlock()
	}
	ren := func(x mir.LocalID) mir.LocalID {
		if n, ok := mine[x]; ok {
			return n
		}
		return x
	}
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
	l.head.Slow = true
	for _, p := range l.entries {
		p.Term = copyTerm(p.Term, func(x mir.LocalID) mir.LocalID { return x }, func(b *mir.Block) *mir.Block {
			if b == l.head {
				return first
			}
			return b
		})
	}
	return twin[l.head]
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
		q := v.h.resolve(r.Place)
		for _, p := range []mir.Place{r.Place, q} {
			for _, j := range p.Proj {
				if j.Kind == mir.ProjIndex {
					return false
				}
			}
		}
		return !v.h.assigned[r.Place.Local] && v.h.invariant(q)
	}
	return false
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

func sameCheck(a, b rangeCheck) bool {
	same := func(x, y mir.Operand) bool {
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
	ren := func(x mir.LocalID) mir.LocalID {
		if n, ok := v.fresh[x]; ok {
			return n
		}
		return x
	}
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
		r = &mir.Len{Place: s.Place}
	default:
		panic("opt: value of an unstable local")
	}
	n := v.emit(r, v.f.Locals[x].Type)
	v.fresh[x] = n.Place.Local
	return n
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
func (v *versioner) need(op string, a, b mir.Operand) {
	if a.Kind == mir.OpConst && b.Kind == mir.OpConst {
		x, ok1 := a.Const.(int64)
		y, ok2 := b.Const.(int64)
		if ok1 && ok2 && (op == "<=" && x <= y || op == ">=" && x >= y) {
			return
		}
	}
	c := v.emit(&mir.Binary{Op: op, X: a, Y: b}, v.u.Basic(types.Bool))
	next := v.f.NewBlock()
	v.out.Term = &mir.If{Cond: c, Then: next, Else: v.slow, Likely: 1}
	v.out = next
}

func (v *versioner) unsigned(o mir.Operand) mir.Operand {
	t := v.u.Basic(types.Uint64)
	return v.emit(&mir.Cast{X: o, To: t}, t)
}

func (v *versioner) rangeTest(op string, k []linearTerm, right linear, checks []rangeCheck) {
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
	if op == "<" || op == "<=" {
		v.need("<=", r, *v.k(bigCount))
	} else {
		v.need(">=", r, *v.k(-bigCount))
	}
	v.need(">=", first, *v.k(0))
	v.need("<=", first, last)
	limit := bigCount
	for _, c := range checks {
		if c.at.scale != nil && !isOne(c.at.scale) {
			limit = bigScaled
		}
	}
	v.need("<=", last, *v.k(limit))
	for _, c := range checks {
		lo, hi := *v.k(0), *v.k(0)
		if s := c.at.scale; s != nil {
			lo, hi = first, last
			if !isOne(s) {
				f := v.value(*s)
				v.need(">=", f, *v.k(0))
				v.need("<=", f, *v.k(bigScaled))
				lo, hi = v.binary("*", first, f), v.binary("*", last, f)
			}
			if !isOne(s) || len(c.at.terms) > 0 {
				v.need(">=", v.sum(lo, c.at.terms, false), *v.k(0))
			}
		}
		less := "<"
		if c.end {
			less = "<="
		}
		v.need(less, v.unsigned(v.sum(hi, c.at.terms, false)), v.unsigned(v.value(c.n)))
	}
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

type renamer func(mir.LocalID) mir.LocalID

func (ren renamer) place(p mir.Place) mir.Place {
	p.Local, p.Proj = ren(p.Local), slices.Clone(p.Proj)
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
		return &mir.Forget{Local: ren(s.Local)}
	case *mir.StorageDead:
		return &mir.StorageDead{Local: ren(s.Local), Pos: s.Pos}
	case *mir.BoundsCheck:
		return &mir.BoundsCheck{Idx: ren.operand(s.Idx), Len: ren.operand(s.Len), Slice: s.Slice, Pos: s.Pos}
	case *mir.NonZero:
		return &mir.NonZero{X: ren.operand(s.X), Pos: s.Pos}
	case *mir.Hold:
		return &mir.Hold{Holder: ren(s.Holder), Args: ren.operands(s.Args), Pos: s.Pos}
	case *mir.Keep:
		return &mir.Keep{Local: ren(s.Local)}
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
