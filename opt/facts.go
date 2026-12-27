package opt

import (
	"github.com/anicoll/alloy/mir"
)

// A term is something facts talk about: an int local, a constant, or the
// length of a list or string place.
type term struct {
	kind uint8
	n    int64
}

const (
	tLocal uint8 = iota + 1
	tConst
	tLen
)

func local(l mir.LocalID) term { return term{tLocal, int64(l)} }
func konst(v int64) term       { return term{tConst, v} }

type factKind uint8

const (
	fLT     factKind = iota + 1 // a < b
	fLE                         // a <= b
	fNonNeg                     // a >= 0
	fCmp                        // bool local c == (a op b)
	fNoHeap                     // local a owns no heap storage: its drop does nothing
	fDiscr                      // int local c holds the variant of local a
)

type fact struct {
	kind factKind
	a, b term
	c    mir.LocalID
	op   string
}

// facts that hold on every path to a point.
type facts map[fact]bool

func (s facts) clone() facts {
	n := make(facts, len(s))
	for k := range s {
		n[k] = true
	}
	return n
}

// intersect removes from s what o lacks and reports whether s shrank.
func (s facts) intersect(o facts) bool {
	shrank := false
	for k := range s {
		if !o[k] {
			delete(s, k)
			shrank = true
		}
	}
	return shrank
}

func (s facts) lt(a, b term) { s[fact{kind: fLT, a: a, b: b}] = true }
func (s facts) le(a, b term) { s[fact{kind: fLE, a: a, b: b}] = true }

// bound records a < b or a <= b, and the same against every length b is at
// most, so that the fact outlives the temporary b.
func (s facts) bound(a, b term, strict bool) {
	kind := fLE
	if strict {
		kind = fLT
	}
	var lens []term
	for k := range s {
		if k.kind == fLE && k.a == b && k.b.kind == tLen {
			lens = append(lens, k.b)
		}
	}
	s[fact{kind: kind, a: a, b: b}] = true
	for _, l := range lens {
		s[fact{kind: kind, a: a, b: l}] = true
	}
}

// less proves a < b (strict) or a <= b by chaining facts.
func (s facts) less(a, b term, strict bool) bool {
	if a.kind == tConst && b.kind == tConst {
		return a.n < b.n || !strict && a.n == b.n
	}
	// x >= c is c-1 < x, which lets one search handle constant lower bounds.
	if a.kind == tConst && !strict {
		if a.n == -1<<63 {
			return true
		}
		a, strict = konst(a.n-1), true
	}
	if a == b && !strict {
		return true
	}
	type node struct {
		t      term
		strict bool
	}
	seen := map[node]bool{}
	work := []node{{a, false}}
	for len(work) > 0 {
		x := work[len(work)-1]
		work = work[:len(work)-1]
		for k := range s { // order only affects the search, not the answer
			if k.kind != fLT && k.kind != fLE {
				continue
			}
			st := x.strict || k.kind == fLT
			switch {
			case k.a == x.t:
			case x.t.kind == tConst && k.a.kind == tConst && k.a.n >= x.t.n:
				st = st || k.a.n > x.t.n
			default:
				continue
			}
			y := node{k.b, st}
			if y.t == b && (st || !strict) {
				return true
			}
			if y.t.kind == tConst && b.kind == tConst && (y.t.n < b.n || y.t.n == b.n && (st || !strict)) {
				return true
			}
			if !seen[y] {
				seen[y] = true
				work = append(work, y)
			}
		}
	}
	return false
}

func (s facts) nonNeg(t term) bool {
	if t.kind == tLen || t.kind == tConst && t.n >= 0 {
		return true
	}
	return s[fact{kind: fNonNeg, a: t}] || t.kind == tLocal && s.less(konst(0), t, false)
}

// bounded reports t <= 1<<47: at most a list length (maxListLen in check is
// 1<<47), so sums and differences of bounded values cannot wrap.
func (s facts) bounded(t term) bool {
	if t.kind == tLen || s.less(t, konst(1<<47), false) {
		return true
	}
	for k := range s {
		if (k.kind == fLT || k.kind == fLE) && k.b.kind == tLen && s.less(t, k.b, false) {
			return true
		}
	}
	return false
}

// eliminate forgets a value that is gone but keeps what followed through it:
// x <= t <= y still says x <= y.
func (s facts) eliminate(t term) {
	var below, above []fact
	for k := range s {
		if k.kind != fLT && k.kind != fLE || k.a == k.b {
			continue
		}
		if k.b == t {
			below = append(below, k)
		}
		if k.a == t {
			above = append(above, k)
		}
	}
	for _, x := range below {
		for _, y := range above {
			kind := fLE
			if x.kind == fLT || y.kind == fLT {
				kind = fLT
			}
			if x.a != y.b && (x.a.kind != tConst || y.b.kind != tConst) {
				s[fact{kind: kind, a: x.a, b: y.b}] = true
			}
		}
	}
	s.forget(t)
}

// forget drops every fact that mentions t.
func (s facts) forget(t term) {
	for k := range s {
		if k.a == t || k.b == t || t.kind == tLocal && (k.kind == fCmp || k.kind == fDiscr) && int64(k.c) == t.n {
			delete(s, k)
		}
	}
}
