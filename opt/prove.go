package opt

import (
	"fmt"
	"math/bits"
	"slices"

	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/own/flow"
	"github.com/anicoll/alloy/types"
)

// prove runs one forward "true on every path" analysis and uses it to delete
// bounds checks that cannot fail and drops of values that own nothing.
//
// The fixed point starts from "everything is true" on paths not seen yet, so
// loop facts (i stays non-negative) come out by induction. It ends only when
// each block's facts follow from all its predecessors, which makes them sound.
type prover struct {
	f *mir.Func
	g *flow.Graph
	// src is the place a local borrows, if its only definition is that Ref.
	src map[mir.LocalID]mir.Place
	// defn is a local's only definition, for recognising shapes such as
	// base + (hi-base)/2 across temporaries.
	defn map[mir.LocalID]mir.Rvalue
	// defAt is where that definition sits; midpoint only trusts shapes
	// defined earlier in the block being processed (cur), with no write
	// to base or hi in between.
	defAt map[mir.LocalID]stmtPos
	cur   stmtPos
	// same is the reference a local is a copy of, if both are set once.
	same map[mir.LocalID]mir.LocalID
	// muts lists the places a local may hold a mutable borrow of.
	muts map[mir.LocalID][]mir.Place
	// lent are the locals that are borrowed mutably somewhere: whoever holds
	// the borrow writes them without an assignment to see.
	lent    []bool
	defs    []int
	exposed []bool // address taken: nothing about it is tracked
	// lent locals are borrowed somewhere: a write through a mut borrow is no
	// definition that scan counts, so evenProduct leaves them alone.
	lent   []bool
	places []mir.Place
	ids    map[string]int
	// home is the only block that mentions an unnamed temporary; its facts
	// are dropped on leaving so that the sets stay small.
	home []*mir.Block
}

const maxFacts = 600 // beyond this, start again with none (always safe)

type stmtPos struct {
	block *mir.Block
	idx   int
}

func prove(f *mir.Func, o Options) {
	p := &prover{f: f, g: flow.NewGraph(f), src: map[mir.LocalID]mir.Place{}, muts: map[mir.LocalID][]mir.Place{}, same: map[mir.LocalID]mir.LocalID{},
		defn: map[mir.LocalID]mir.Rvalue{}, defAt: map[mir.LocalID]stmtPos{},
		defs: make([]int, len(f.Locals)), exposed: make([]bool, len(f.Locals)), lent: make([]bool, len(f.Locals)), ids: map[string]int{}}
	p.scan()
	p.homes()
	in := map[*mir.Block]facts{p.g.Order[0]: {}}
	for changed := true; changed; {
		changed = false
		for _, b := range p.g.Order {
			if in[b] == nil {
				continue
			}
			s := in[b].clone()
			for i, st := range b.Stmts {
				p.cur = stmtPos{b, i}
				p.stmt(s, st)
			}
			for i, n := range mir.Succs(b.Term) {
				e := s.clone()
				p.edge(e, b.Term, i)
				p.prune(e, b)
				if in[n] == nil {
					in[n] = e
					changed = true
				} else if in[n].intersect(e) {
					changed = true
				}
			}
		}
	}
	for _, b := range p.g.Order {
		s := in[b].clone()
		out := make([]mir.Stmt, 0, len(b.Stmts))
		for i, st := range b.Stmts {
			p.cur = stmtPos{b, i}
			switch st := st.(type) {
			case *mir.BoundsCheck:
				if !o.NoBoundsElim && p.inBounds(s, st) {
					p.stmt(s, st)
					continue
				}
			case *mir.Drop:
				if !o.NoDropElide && p.heapless(s, st.Place) {
					p.stmt(s, st)
					continue
				}
			case *mir.Assign:
				// x / 2^k is x >> k when x >= 0 is known: one shift in
				// place of the bias sequence a signed division needs.
				// For /2 an even numerator does as well, sign aside: an
				// even value divides exactly, so truncating division
				// and the arithmetic shift agree.
				if b, ok := st.X.(*mir.Binary); ok && b.Op == "/" && !o.NoBoundsElim && b.Y.Kind == mir.OpConst {
					if c, isC := b.Y.Const.(int64); isC && c >= 2 && c&(c-1) == 0 {
						a, aok := p.term(b.X)
						if (aok && s.nonNeg(a)) || (c == 2 && p.evenProduct(b.X)) {
							b.Op = ">>"
							b.Y.Const = int64(bits.TrailingZeros64(uint64(c)))
						}
					}
				}
			}
			p.stmt(s, st)
			out = append(out, st)
		}
		b.Stmts = out
	}
}

func (p *prover) scan() {
	for _, b := range p.g.Order {
		for i, s := range b.Stmts {
			flow.Stmt(s, func(q mir.Place, a flow.Acc, _ *mir.Operand) {
				if a == flow.Borrow || a == flow.BorrowMut {
					p.lent[q.Local] = true
				}
			})
			switch s := s.(type) {
			case *mir.Assign:
				if len(s.Dst.Proj) == 0 {
					p.defs[s.Dst.Local]++
					p.defn[s.Dst.Local] = s.X
					p.defAt[s.Dst.Local] = stmtPos{b, i}
					if u, ok := s.X.(*mir.Use); ok && u.X.Kind != mir.OpConst && len(u.X.Place.Proj) == 0 &&
						p.f.Locals[s.Dst.Local].Type.Kind == types.Ref {
						p.same[s.Dst.Local] = u.X.Place.Local
					}
					if r, ok := s.X.(*mir.Ref); ok {
						p.src[s.Dst.Local] = r.Place
					}
				}
				if r, ok := s.X.(*mir.Ref); ok && r.Mut {
					p.lent[r.Place.Local] = true
				}
			case *mir.Call:
				if len(s.Dst.Proj) == 0 {
					p.defs[s.Dst.Local]++
				}
			}
		}
	}
	for l := range p.defs {
		if p.defs[l] != 1 {
			delete(p.src, mir.LocalID(l))
			delete(p.same, mir.LocalID(l))
			delete(p.defn, mir.LocalID(l))
			delete(p.defAt, mir.LocalID(l))
		}
	}
	// Follow mutable borrows through copies and aggregates.
	for changed := true; changed; {
		changed = false
		add := func(d mir.LocalID, ps ...mir.Place) {
		next:
			for _, q := range ps {
				for _, have := range p.muts[d] {
					if key(have) == key(q) {
						continue next
					}
				}
				p.muts[d] = append(p.muts[d], q)
				changed = true
			}
		}
		for _, b := range p.g.Order {
			for _, s := range b.Stmts {
				a, ok := s.(*mir.Assign)
				if !ok {
					continue
				}
				d := a.Dst.Local
				if r, ok := a.X.(*mir.Ref); ok {
					if r.Mut {
						add(d, r.Place)
					}
					add(d, p.muts[r.Place.Local]...)
					continue
				}
				flow.RvalueOperands(a.X, func(o *mir.Operand) {
					if o.Kind != mir.OpConst && o.Place.Local != d {
						add(d, p.muts[o.Place.Local]...)
					}
				})
			}
		}
	}
	for _, b := range p.g.Order {
		for _, s := range b.Stmts {
			a, ok := s.(*mir.Assign)
			if !ok {
				continue
			}
			if in, ok := a.X.(*mir.Intrinsic); ok && in.Op == hir.PtrOfPlace {
				for _, o := range in.Args {
					if o.Kind == mir.OpConst {
						continue
					}
					l := o.Place.Local
					p.exposed[l] = true
					if q, ok := p.src[l]; ok {
						p.exposed[q.Local] = true
					}
					for _, q := range p.muts[l] {
						p.exposed[q.Local] = true
					}
				}
			}
		}
	}
}

func (p *prover) homes() {
	p.home = make([]*mir.Block, len(p.f.Locals))
	shared := make([]bool, len(p.f.Locals))
	var cur *mir.Block
	note := func(q mir.Place, _ flow.Acc, _ *mir.Operand) {
		l := q.Local
		if p.home[l] != nil && p.home[l] != cur {
			shared[l] = true
		}
		p.home[l] = cur
	}
	for _, b := range p.g.Order {
		cur = b
		for _, s := range b.Stmts {
			flow.Stmt(s, note)
		}
		flow.Term(b.Term, note)
	}
	for l, v := range p.f.Locals {
		if shared[l] || v.Name != "" || l <= p.f.NParams {
			p.home[l] = nil
		}
	}
}

// prune drops facts about temporaries that end with block b, keeping what
// followed through them: x <= t <= y still says x <= y.
func (p *prover) prune(s facts, b *mir.Block) {
	gone := func(t term) bool { return t.kind == tLocal && p.home[t.n] == b }
	var dead []term
	seen := map[term]bool{}
	for k := range s {
		for _, t := range []term{k.a, k.b} {
			if gone(t) && !seen[t] {
				seen[t] = true
				dead = append(dead, t)
			}
		}
		if (k.kind == fCmp || k.kind == fDiscr) && p.home[k.c] == b {
			delete(s, k)
		}
	}
	// In a fixed order, so that the result does not depend on map order.
	slices.SortFunc(dead, func(x, y term) int { return int(x.n - y.n) })
	for _, t := range dead {
		s.eliminate(t)
	}
}

func key(p mir.Place) string {
	s := fmt.Sprint(p.Local)
	for _, j := range p.Proj {
		s += fmt.Sprintf("/%d.%d.%d", j.Kind, j.V, j.N)
		if j.Kind == mir.ProjIndex {
			s += fmt.Sprintf("[%d %v %s]", j.Idx.Kind, j.Idx.Const, key(j.Idx.Place))
		}
	}
	return s
}

// canon rewrites a place reached through a once-assigned reference into the
// place that reference borrowed.
func (p *prover) canon(q mir.Place) mir.Place {
	for n := 0; n < 8 && len(q.Proj) > 0 && q.Proj[0].Kind == mir.ProjDeref; n++ {
		if o, ok := p.same[q.Local]; ok && p.defs[o] <= 1 {
			q.Local = o
			continue
		}
		s, ok := p.src[q.Local]
		if !ok || p.f.Locals[q.Local].Type.Kind != types.Ref {
			break
		}
		q = mir.Place{Local: s.Local, Proj: append(append([]mir.Proj(nil), s.Proj...), q.Proj[1:]...)}
	}
	return q
}

// lenTerm names the length of place q. It fails when something could change the
// length without the analysis seeing a write or a mutable borrow of the place.
func (p *prover) lenTerm(q mir.Place) (term, bool) {
	orig := q
	q = p.canon(q)
	for _, j := range q.Proj {
		// The length of a list inside a list isn't tracked, but a shared
		// borrow of one, set once, carries its own copy.
		if l := p.f.Locals[orig.Local].Type; j.Kind == mir.ProjIndex && len(orig.Proj) == 1 &&
			l.Kind == types.Ref && !l.Mut && p.defs[orig.Local] == 1 {
			q = orig
			break
		}
	}
	t := p.f.PlaceType(q)
	if t.Kind == types.Array {
		return konst(t.Len), true
	}
	if t.Kind != types.List && t.Kind != types.String || p.exposed[q.Local] {
		return term{}, false
	}
	at := p.f.Locals[q.Local].Type
	deref := false
	for _, j := range q.Proj {
		if j.Kind == mir.ProjIndex || j.Kind == mir.ProjDeref && at.Kind == types.RawPtr {
			return term{}, false
		}
		deref = deref || j.Kind == mir.ProjDeref
		at = j.Type
	}
	// Reassigning a reference is allowed while what it pointed to is borrowed,
	// so a path through one is only stable if it is set once.
	if deref && p.defs[q.Local] > 1 {
		return term{}, false
	}
	k := key(q)
	id, ok := p.ids[k]
	if !ok {
		id = len(p.places)
		p.ids[k] = id
		p.places = append(p.places, q)
	}
	return term{tLen, int64(id)}, true
}

// changed forgets what a write, move or mutable borrow of q may invalidate.
func (p *prover) changed(s facts, q mir.Place) {
	s.forget(local(q.Local))
	p.lenChanged(s, q)
	if c := p.canon(q); c.Local != q.Local {
		s.forget(local(c.Local))
		p.lenChanged(s, c)
	}
}

func (p *prover) lenChanged(s facts, q mir.Place) {
next:
	for id, l := range p.places {
		if l.Local != q.Local || len(q.Proj) > len(l.Proj) {
			continue // writing inside an element leaves the length alone
		}
		for i, j := range q.Proj {
			if j.Kind == mir.ProjField && l.Proj[i].Kind == mir.ProjField && j.N != l.Proj[i].N {
				continue next
			}
		}
		s.forget(term{tLen, int64(id)})
	}
}

// reaches handles a local handed to a call: anything it can mutate changes.
// This matters for two-phase borrows, where the place may be read between the
// borrow and the call.
func (p *prover) reaches(s facts, o mir.Operand) {
	if o.Kind == mir.OpConst {
		return
	}
	l := o.Place.Local
	for _, q := range p.muts[l] {
		p.changed(s, q)
	}
	if t := p.f.Locals[l].Type; t.Kind == types.Ref && t.Mut {
		p.changed(s, mir.L(l))
	}
}

func signed(t *types.Type) bool { return t != nil && t.IsSigned() }

// term names an int operand.
func (p *prover) term(o mir.Operand) (term, bool) {
	if o.Kind == mir.OpConst {
		if v, ok := o.Const.(int64); ok && signed(o.Type) {
			return konst(v), true
		}
		return term{}, false
	}
	l := o.Place.Local
	if len(o.Place.Proj) != 0 || p.exposed[l] || !signed(p.f.Locals[l].Type) {
		return term{}, false
	}
	return local(l), true
}

// newValue stands for the value being assigned while its facts are worked out.
var newValue = term{kind: 255}

// gen returns the facts about the value x computes, from the facts before it.
func (p *prover) gen(s facts, dst mir.LocalID, x mir.Rvalue) []fact {
	v := newValue
	var out []fact
	lt := func(a, b term) { out = append(out, fact{kind: fLT, a: a, b: b}) }
	le := func(a, b term) { out = append(out, fact{kind: fLE, a: a, b: b}) }
	nonneg := func() { out = append(out, fact{kind: fNonNeg, a: v}) }
	eq := func(t term) { le(v, t); le(t, v) }
	// copyOf carries every fact about l over to the new value.
	copyOf := func(l mir.LocalID) {
		t := local(l)
		for k := range s {
			switch {
			case k.kind == fCmp || k.kind == fDiscr:
				if k.c == l {
					k.c = -1
					out = append(out, k)
				}
			case k.a == t:
				k.a = v
				out = append(out, k)
			case k.b == t:
				k.b = v
				out = append(out, k)
			}
		}
		if p.f.Locals[l].Type.IsInt() && signed(p.f.Locals[l].Type) {
			eq(t)
		}
	}
	noheap := func() { out = append(out, fact{kind: fNoHeap, a: v}) }
	whole := func(o mir.Operand) (mir.LocalID, bool) {
		l := o.Place.Local
		return l, o.Kind != mir.OpConst && len(o.Place.Proj) == 0 && !p.exposed[l]
	}
	lenOf := func(q mir.Place) {
		nonneg()
		if t, ok := p.lenTerm(q); ok {
			eq(t)
		}
	}
	dt := p.f.Locals[dst].Type
	switch x := x.(type) {
	case *mir.Use:
		if x.X.Kind == mir.OpConst {
			if k, ok := p.term(x.X); ok {
				eq(k)
				if k.n >= 0 {
					nonneg()
				}
			}
			if dt.Kind == types.String || x.X.Const == nil && (dt.Kind == types.List || dt.Kind == types.Enum) {
				noheap()
			}
		} else if l, ok := whole(x.X); ok && p.f.Locals[l].Type == dt {
			copyOf(l)
		}
	case *mir.Len:
		lenOf(x.Place)
	case *mir.Intrinsic:
		switch {
		case x.Op == hir.ListFromRaw && len(x.Args) == 3:
			// The new list has exactly the length it was given.
			n, ok := p.term(x.Args[1])
			l, lok := p.lenTerm(mir.L(dst))
			if ok && lok {
				le(l, n)
				le(n, l)
			}
		case x.Op == hir.Len && len(x.Args) == 1 && x.Args[0].Kind != mir.OpConst && len(x.Args[0].Place.Proj) == 0:
			r := x.Args[0].Place.Local
			if t := p.f.Locals[r].Type; t.Kind == types.Ref {
				lenOf(mir.L(r).With(mir.Proj{Kind: mir.ProjDeref, Type: t.Elem}))
			}
		case (x.Op == hir.Likely || x.Op == hir.Unlikely) && len(x.Args) == 1:
			if l, ok := whole(x.Args[0]); ok {
				copyOf(l)
			}
		}
	case *mir.Cast:
		from := x.X.Type
		if from == nil || !signed(dt) || dt.Bits() < 64 {
			break
		}
		if from.IsInt() && !from.IsSigned() && from.Bits() < 64 {
			nonneg()
			lt(v, konst(1<<from.Bits()))
		} else if l, ok := whole(x.X); ok && p.f.Locals[l].Type == dt {
			copyOf(l)
		}
	case *mir.Unary:
		if l, ok := whole(x.X); ok && x.Op == "!" {
			for k := range s {
				if k.kind == fCmp && k.c == l {
					if n, ok := negate[k.op]; ok {
						k.c, k.op = -1, n
						out = append(out, k)
					}
				}
			}
		}
	case *mir.Binary:
		a, aok := p.term(x.X)
		b, bok := p.term(x.Y)
		if _, cmp := negate[x.Op]; cmp {
			if aok && bok {
				out = append(out, fact{kind: fCmp, a: a, b: b, c: -1, op: x.Op})
			}
			// discr == k, for matches lowered to a test.
			if l, ok := whole(x.X); ok && x.Y.Kind == mir.OpConst {
				for k := range s {
					if k.kind == fDiscr && k.c == l {
						if n, ok := x.Y.Const.(int64); ok {
							out = append(out, fact{kind: fCmp, a: k.a, b: konst(n), c: -1, op: "d" + x.Op})
						}
					}
				}
			}
			break
		}
		if !signed(dt) || !aok || !bok {
			break
		}
		op := x.Op
		if op == "+" && a.kind == tConst {
			a, b = b, a
		}
		if (op == "+" || op == "-") && b.kind == tConst && b.n < 0 && b.n > -1<<32 {
			b.n = -b.n
			op = map[string]string{"+": "-", "-": "+"}[op]
		}
		small := b.kind == tConst && b.n >= 0 && b.n <= 1<<32
		switch op {
		case "+":
			if small && a.kind == tLocal {
				if b.n == 0 {
					copyOf(x.X.Place.Local)
					break
				}
				// The sum must not wrap: a+1 is safe below any int, and no list
				// is anywhere near 1<<62 long (maxListLen in check).
				// A narrow type wraps much earlier, so there only its own
				// constant bounds count.
				wide := dt.Bits() == 64
				safe := false
				var above, below []fact
				for k := range s {
					if (k.kind == fLT || k.kind == fLE) && k.a.kind == tConst && k.b == a {
						below = append(below, k)
					}
					if (k.kind == fLT || k.kind == fLE) && k.a == a {
						if k.kind == fLT {
							above = append(above, k)
							safe = safe || b.n == 1
						}
						if wide {
							safe = safe || k.b.kind == tLen || k.b.kind == tConst && k.b.n < 1<<62
						} else {
							safe = safe || k.b.kind == tConst && k.b.n+b.n < 1<<(dt.Bits()-1)
						}
					}
				}
				if !safe {
					break
				}
				lt(a, v)
				// Constant lower bounds still hold, stated the same way so that
				// they survive the join at a loop header.
				for _, k := range below {
					out = append(out, fact{kind: k.kind, a: k.a, b: v})
				}
				if s.nonNeg(a) {
					nonneg()
				}
				if b.n == 1 {
					for _, k := range above {
						le(v, k.b)
					}
				}
				break
			}
			if base, hi, strict, lens, ok := p.midpoint(s, x); ok {
				le(base, v)
				if strict {
					lt(v, hi)
				} else {
					le(v, hi)
				}
				for _, l := range lens {
					le(v, l)
					if strict {
						lt(v, l)
					}
				}
				nonneg()
				break
			}
			if dt.Bits() == 64 && a.kind == tLocal && b.kind == tLocal && s.nonNeg(a) && s.nonNeg(b) && s.bounded(a) && s.bounded(b) {
				le(a, v)
				le(b, v)
				nonneg()
			}
		case "-":
			if small && s.nonNeg(a) {
				if b.n > 0 {
					lt(v, a)
				} else {
					le(v, a)
				}
				if s.less(b, a, false) {
					nonneg()
				}
			}
			if a.kind == tLocal && b.kind == tLocal && s.nonNeg(a) && s.nonNeg(b) {
				// No wrap: a-b stays within [-(1<<47), 1<<47].
				le(v, a)
				if s.less(b, a, false) {
					nonneg()
					if s.less(b, a, true) {
						le(konst(1), v)
					}
				}
			}
		case "%":
			if s.nonNeg(a) && s.nonNeg(b) {
				nonneg()
				lt(v, b) // b == 0 panics in NonZero before this
				le(v, a)
			}
		case "/", ">>":
			if s.nonNeg(a) && s.nonNeg(b) {
				nonneg()
				le(v, a)
				if s.less(konst(0), a, true) && b.kind == tConst &&
					((op == "/" && b.n >= 2) || (op == ">>" && b.n >= 1 && b.n < 63)) {
					lt(v, a)
				}
			}
		case "&":
			for _, m := range []term{a, b} {
				if s.nonNeg(m) {
					nonneg()
					le(v, m)
				}
			}
		}
	case *mir.Discr:
		if len(x.Place.Proj) == 0 && !p.exposed[x.Place.Local] {
			out = append(out, fact{kind: fDiscr, a: local(x.Place.Local), c: -1})
		}
	case *mir.Aggregate:
		switch {
		case dt.Kind == types.Enum && x.V < len(dt.Named.Variants) && emptyVariant(dt, x.V):
			noheap()
		case dt.Kind == types.List && len(x.Elems) == 0:
			noheap()
		}
	}
	return out
}

// midpoint recognises the binary-search midpoint base + (hi-base)/k (or
// >> k) among the operands of a "+", through single-definition temporaries.
// When 0 <= base <= hi is known and hi is bounded, nothing wraps and the
// result t satisfies base <= t <= hi, and t < hi when base < hi, because
// (hi-base)/k is at most hi-base-1 then. It returns the base and hi terms,
// whether base < hi is known, and the lengths hi is at most.
//
// The shape rests on definitions, not on facts, so none of the four values may
// be lent mutably anywhere: a call can then change one without a definition.
func (p *prover) midpoint(s facts, x *mir.Binary) (term, term, bool, []term, bool) {
	whole := func(o mir.Operand) (mir.LocalID, bool) {
		l := o.Place.Local
		return l, o.Kind != mir.OpConst && len(o.Place.Proj) == 0 && !p.exposed[l] && !p.lent[l] && signed(p.f.Locals[l].Type)
	}
	for _, pair := range [2][2]mir.Operand{{x.X, x.Y}, {x.Y, x.X}} {
		base, ok1 := whole(pair[0])
		div, ok2 := whole(pair[1])
		if !ok1 || !ok2 {
			continue
		}
		d, ok := p.defn[div].(*mir.Binary)
		if !ok || d.Y.Kind != mir.OpConst {
			continue
		}
		k, isK := d.Y.Const.(int64)
		if !isK || !(d.Op == "/" && k >= 2 || d.Op == ">>" && k >= 1 && k < 63) {
			continue
		}
		span, ok := whole(d.X)
		if !ok {
			continue
		}
		sub, ok := p.defn[span].(*mir.Binary)
		if !ok || sub.Op != "-" {
			continue
		}
		hi, ok1 := whole(sub.X)
		at, ok2 := whole(sub.Y)
		if !ok1 || !ok2 || at != base {
			continue
		}
		// span must still describe the current base and hi: both
		// temporaries defined earlier in this block, and neither
		// operand written since span was computed.
		sp, okS := p.defAt[span]
		dp, okD := p.defAt[div]
		if !okS || !okD || sp.block != p.cur.block || dp.block != p.cur.block || sp.idx >= p.cur.idx || dp.idx >= p.cur.idx {
			continue
		}
		stale := false
		for i := sp.idx + 1; i < p.cur.idx && !stale; i++ {
			switch w := p.cur.block.Stmts[i].(type) {
			case *mir.Assign:
				stale = w.Dst.Local == base || w.Dst.Local == hi
			case *mir.Call:
				stale = w.Dst.Local == base || w.Dst.Local == hi
			}
		}
		if stale {
			continue
		}
		tb, th := local(base), local(hi)
		if !s.nonNeg(tb) || !s.less(tb, th, false) || !s.bounded(th) {
			continue
		}
		// Lengths hi is at most, so the caller can bound the result by them
		// directly: that is what survives hi = mid at the loop-head join.
		var lens []term
		for k := range s {
			if (k.kind == fLT || k.kind == fLE) && k.a == th && k.b.kind == tLen {
				lens = append(lens, k.b)
			}
		}
		return tb, th, s.less(tb, th, true), lens, true
	}
	return term{}, term{}, false, nil, false
}

// wholeSigned names a signed local held whole that only assignments and calls
// write: it is never borrowed, and defs counts every value it has, so not a
// parameter that is assigned to.
func (p *prover) wholeSigned(o mir.Operand) (mir.LocalID, bool) {
	l := o.Place.Local
	return l, o.Kind != mir.OpConst && len(o.Place.Proj) == 0 && !p.exposed[l] && !p.lent[l] &&
		(int(l) > p.f.NParams || p.defs[l] == 0) && signed(p.f.Locals[l].Type)
}

// chase follows single-definition copies (t = u) from l and returns the
// local finally read, with every local passed through.
func (p *prover) chase(l mir.LocalID) (mir.LocalID, []mir.LocalID, bool) {
	chain := []mir.LocalID{l}
	seen := map[mir.LocalID]bool{l: true}
	for {
		u, ok := p.defn[chain[len(chain)-1]].(*mir.Use)
		if !ok {
			return chain[len(chain)-1], chain, true
		}
		m, ok := p.wholeSigned(u.X)
		if !ok || seen[m] {
			return 0, nil, false
		}
		seen[m] = true
		chain = append(chain, m)
	}
}

// resolve names the local operand o finally reads, through copies.
func (p *prover) resolve(o mir.Operand) (mir.LocalID, []mir.LocalID, bool) {
	l, ok := p.wholeSigned(o)
	if !ok {
		return 0, nil, false
	}
	return p.chase(l)
}

// evenConst reports whether operand o is a known even constant.
func (p *prover) evenConst(o mir.Operand) bool {
	if o.Kind == mir.OpConst {
		v, ok := o.Const.(int64)
		return ok && signed(o.Type) && v%2 == 0
	}
	if l, ok := p.wholeSigned(o); ok {
		if u, ok := p.defn[l].(*mir.Use); ok && u.X.Kind == mir.OpConst {
			v, cok := u.X.Const.(int64)
			return cok && signed(u.X.Type) && v%2 == 0
		}
	}
	return false
}

// evenProduct reports whether o is provably even through a product with an
// even factor: a constant even operand, or consecutive factors t and t+1,
// one of which is even whatever t is. Parity survives wrapping, so no
// sign or bound facts are needed.
func (p *prover) evenProduct(o mir.Operand) bool {
	if p.evenConst(o) {
		return true
	}
	pl, ok := p.wholeSigned(o)
	if !ok {
		return false
	}
	pr, _, ok := p.chase(pl)
	if !ok {
		return false
	}
	prod, ok := p.defn[pr].(*mir.Binary)
	if !ok || prod.Op != "*" {
		return false
	}
	if p.evenConst(prod.X) || p.evenConst(prod.Y) {
		return true
	}
	for _, pair := range [2][2]mir.Operand{{prod.X, prod.Y}, {prod.Y, prod.X}} {
		if p.consecutive(pair[0], pair[1], pr) {
			return true
		}
	}
	return false
}

// consecutive reports whether fa reads t and fb reads t+1, with t unwritten
// between the t+1 and the product pr (both in this block, before the
// statement being rewritten), so fa*fb is even.
func (p *prover) consecutive(fa, fb mir.Operand, pr mir.LocalID) bool {
	l, lchain, ok := p.resolve(fa)
	if !ok {
		return false
	}
	m, mchain, ok := p.resolve(fb)
	if !ok {
		return false
	}
	plus, ok := p.defn[m].(*mir.Binary)
	if !ok || plus.Op != "+" {
		return false
	}
	one := func(o mir.Operand) bool {
		v, ok := o.Const.(int64)
		return o.Kind == mir.OpConst && ok && v == 1 && signed(o.Type)
	}
	var base mir.Operand
	switch {
	case one(plus.X):
		base = plus.Y
	case one(plus.Y):
		base = plus.X
	default:
		return false
	}
	b, bchain, ok := p.resolve(base)
	if !ok || b != l {
		return false
	}
	pp, okP := p.defAt[pr]
	mp, okM := p.defAt[m]
	if !okP || !okM || pp.block != p.cur.block || mp.block != p.cur.block || mp.idx >= pp.idx || pp.idx >= p.cur.idx {
		return false
	}
	// The product reads the t+1 itself or copies made of it since.
	for _, c := range mchain[:len(mchain)-1] {
		if d, ok := p.defAt[c]; !ok || d.block != p.cur.block || d.idx <= mp.idx || d.idx >= pp.idx {
			return false
		}
	}
	// Every copy of t was defined in this block before
	// the t+1, and t was not written after the earliest of them: the
	// product still holds t*(t+1) for one t. The final t itself may have
	// no single definition (a parameter, or written more than once); the
	// scan below covers its writes inside the window.
	start := mp.idx
	chain := append(append([]mir.LocalID{}, lchain...), bchain...)
	for _, c := range chain {
		d, ok := p.defAt[c]
		if !ok {
			if c != l {
				return false
			}
			continue
		}
		if d.block != p.cur.block || d.idx >= mp.idx {
			return false
		}
		if d.idx < start {
			start = d.idx
		}
	}
	for i := start + 1; i < pp.idx; i++ {
		switch w := p.cur.block.Stmts[i].(type) {
		case *mir.Assign:
			if w.Dst.Local == l {
				return false
			}
		case *mir.Call:
			if w.Dst.Local == l {
				return false
			}
		}
	}
	return true
}

var negate = map[string]string{"<": ">=", ">=": "<", ">": "<=", "<=": ">", "==": "!=", "!=": "=="}

// emptyVariant reports whether dropping an enum known to be variant v does
// nothing.
func emptyVariant(t *types.Type, v int) bool {
	if t.Named.DropFn != "" {
		return false
	}
	for _, e := range t.Named.Variants[v].Types {
		if e.NeedsDrop() {
			return false
		}
	}
	return true
}

// stmt is the transfer function.
func (p *prover) stmt(s facts, st mir.Stmt) {
	if len(s) > maxFacts {
		clear(s)
	}
	var fresh []fact
	a, isAssign := st.(*mir.Assign)
	if isAssign && len(a.Dst.Proj) == 0 && !p.exposed[a.Dst.Local] {
		fresh = p.gen(s, a.Dst.Local, a.X)
	}
	visit := func(q mir.Place, acc flow.Acc, _ *mir.Operand) {
		switch acc {
		case flow.Move, flow.BorrowMut, flow.Write, flow.Dead, flow.Drop:
			p.changed(s, q)
		}
	}
	switch st := st.(type) {
	case *mir.StorageDead:
		s.eliminate(local(st.Local))
		p.changed(s, mir.L(st.Local))
	case *mir.Forget:
		p.changed(s, mir.L(st.Local))
	case *mir.Call:
		if st.Ptr != nil {
			p.reaches(s, *st.Ptr)
		}
		for _, o := range st.Args {
			p.reaches(s, o)
		}
		flow.Stmt(st, visit)
	case *mir.Assign:
		if in, ok := st.X.(*mir.Intrinsic); ok && in.Op != hir.Len {
			for _, o := range in.Args {
				p.reaches(s, o)
			}
		}
		flow.Stmt(st, visit)
	case *mir.BoundsCheck:
		idx, ok1 := p.term(st.Idx)
		n, ok2 := p.term(st.Len)
		if !ok1 {
			return
		}
		if idx.kind == tLocal {
			s[fact{kind: fNonNeg, a: idx}] = true
		}
		if ok2 {
			s.bound(idx, n, !st.Slice)
		}
	default:
		flow.Stmt(st, visit)
	}
	if fresh == nil {
		return
	}
	d := a.Dst.Local
	dt := local(d)
	for _, k := range fresh {
		// A fact relating the new value to the old one is meaningless now.
		if k.a == dt || k.b == dt {
			continue
		}
		if k.a == newValue {
			k.a = dt
		}
		if k.b == newValue {
			k.b = dt
		}
		if k.c == -1 {
			k.c = d
		}
		s[k] = true
	}
}

// edge adds what is known on successor i of a terminator.
func (p *prover) edge(s facts, t mir.Term, i int) {
	switch t := t.(type) {
	case *mir.If:
		if t.Cond.Kind == mir.OpConst || len(t.Cond.Place.Proj) != 0 {
			return
		}
		var conds []fact
		for k := range s {
			if k.kind == fCmp && k.c == t.Cond.Place.Local {
				conds = append(conds, k)
			}
		}
		for _, k := range conds {
			op := k.op
			isDiscr := op[0] == 'd'
			if isDiscr {
				op = op[1:]
			}
			if i == 1 {
				op = negate[op]
			}
			if isDiscr {
				if op == "==" {
					p.isVariant(s, k.a, k.b.n)
				}
				continue
			}
			switch op {
			case "<":
				s.bound(k.a, k.b, true)
			case "<=":
				s.bound(k.a, k.b, false)
			case ">":
				s.bound(k.b, k.a, true)
			case ">=":
				s.bound(k.b, k.a, false)
			case "==":
				s.le(k.a, k.b)
				s.le(k.b, k.a)
			}
		}
		for _, k := range conds {
			for _, x := range []term{k.a, k.b} {
				if k.op[0] != 'd' && x.kind == tLocal && s.nonNeg(x) {
					s[fact{kind: fNonNeg, a: x}] = true
				}
			}
		}
	case *mir.Switch:
		if t.X.Kind == mir.OpConst || len(t.X.Place.Proj) != 0 || i >= len(t.Vals) {
			return
		}
		var enums []term
		for k := range s {
			if k.kind == fDiscr && k.c == t.X.Place.Local {
				enums = append(enums, k.a)
			}
		}
		for _, e := range enums {
			p.isVariant(s, e, t.Vals[i])
		}
	}
}

func (p *prover) isVariant(s facts, e term, v int64) {
	t := p.f.Locals[e.n].Type
	if t.Kind == types.Enum && v >= 0 && int(v) < len(t.Named.Variants) && emptyVariant(t, int(v)) {
		s[fact{kind: fNoHeap, a: e}] = true
	}
}

func (p *prover) inBounds(s facts, c *mir.BoundsCheck) bool {
	idx, ok1 := p.term(c.Idx)
	n, ok2 := p.term(c.Len)
	return ok1 && ok2 && s.nonNeg(idx) && s.less(idx, n, !c.Slice)
}

func (p *prover) heapless(s facts, q mir.Place) bool {
	if len(q.Proj) != 0 || p.exposed[q.Local] {
		return false
	}
	t := p.f.Locals[q.Local].Type
	if t.Named != nil && t.Named.DropFn != "" {
		return false
	}
	return s[fact{kind: fNoHeap, a: local(q.Local)}]
}
