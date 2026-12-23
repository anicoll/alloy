package flow

import (
	"go/token"
	gotypes "go/types"
	"slices"

	"golang.org/x/tools/go/ssa"
)

// A followed value is one of two things: a reference to the tracked storage, or
// the address of memory that may hold such a reference, perhaps behind more
// addresses. The walk keeps both in Values, because an escape of either is an
// escape. It is not enough to say what a load yields: `*p` reads the storage's
// contents if p is the first and gives the reference itself if p is the second
// (issue #171).
//
// Loads tells them apart. It is the largest number of loads through v that may
// still yield a reference to what the walk started from: 0 for the reference
// itself, 1 for the address of a variable that holds it, and so on. What is
// loaded from the storage has a negative number: storing it and loading it again
// leads no further than before.
//
// The number is an upper bound, and larger is the safe side. A merge has the
// largest of its operands, and the bound of the scale means any number: a load
// leaves it as it is. A value that the walk does not know has the bound as well.

// AnyLoads means that no number of loads is known to lead past the reference.
const AnyLoads = 4

// link says that to has the number of from, changed by the instruction by and
// then by rel.
type link struct {
	from, to ssa.Value
	by       ssa.Instruction
	rel      int
}

// AddResult notes that result comes from the argument arg of a call that the
// walk did not enter, and that the callee sees it with the number rel.
func (tr *Trace) AddResult(arg, result ssa.Value, rel int) {
	tr.links, tr.loads = append(tr.links, link{from: arg, to: result, rel: rel}), nil
}

// AfterLoad is the number of a value loaded through one with the number n.
func AfterLoad(n int) int {
	if n >= AnyLoads {
		return AnyLoads
	}
	return max(n-1, -AnyLoads)
}

// SumLoads is the number of a call's result: n for the argument and rel for the
// result as the callee sees its parameter.
func SumLoads(n, rel int) int {
	if n >= AnyLoads {
		return AnyLoads
	}
	return max(min(n+rel, AnyLoads), -AnyLoads)
}

// Loads returns the number of loads through v that may still yield a reference
// to the tracked storage.
func (tr *Trace) Loads(v ssa.Value) int {
	if tr.loads == nil {
		tr.countLoads()
	}
	if n, ok := tr.loads[v]; ok {
		return n
	}
	return AnyLoads
}

func (tr *Trace) countLoads() {
	links := slices.Clip(tr.links)
	// A store through an address that is followed already adds no value to the
	// walk. The memory may be known under other names too: every followed
	// address whose memory has room for the stored type counts.
	for _, st := range tr.inside {
		for v := range tr.Values {
			if v == st.ins.Addr || MayHold(v.Type(), st.v.Type()) {
				links = append(links, link{from: st.v, to: v, by: st.ins})
			}
		}
	}
	tr.loads = map[ssa.Value]int{}
	for v := range tr.starts {
		tr.loads[v] = 0
	}
	// The numbers only grow and are bounded, so this ends.
	for changed := true; changed; {
		changed = false
		for _, l := range links {
			n, ok := tr.loads[l.from]
			if !ok {
				continue
			}
			switch x := l.by.(type) {
			case *ssa.UnOp:
				if x.Op == token.MUL {
					n = AfterLoad(n)
				}
			case *ssa.Store:
				n++
			}
			n = SumLoads(n, l.rel)
			if old, ok := tr.loads[l.to]; !ok || n > old {
				tr.loads[l.to], changed = n, true
			}
		}
	}
}

// MayHold reports whether memory that a value of type t refers to has room for a
// value of type elem, itself or in a field or an element.
func MayHold(t, elem gotypes.Type) bool {
	switch u := t.Underlying().(type) {
	case *gotypes.Pointer:
		return hasPart(u.Elem(), elem)
	case *gotypes.Slice:
		return hasPart(u.Elem(), elem)
	case *gotypes.Map:
		return hasPart(u.Key(), elem) || hasPart(u.Elem(), elem)
	case *gotypes.Chan:
		return hasPart(u.Elem(), elem)
	case *gotypes.Interface, *gotypes.Signature:
		return true
	}
	return hasPart(t, elem)
}

func hasPart(t, elem gotypes.Type) bool {
	elem = elem.Underlying()
	seen := map[gotypes.Type]bool{} // a type may be the type of many fields
	var visit func(t gotypes.Type) bool
	visit = func(t gotypes.Type) bool {
		if seen[t] {
			return false
		}
		if gotypes.IdenticalIgnoreTags(t.Underlying(), elem) {
			return true
		}
		switch u := t.Underlying().(type) {
		case *gotypes.Array:
			seen[t] = true
			return visit(u.Elem())
		case *gotypes.Struct:
			seen[t] = true
			for f := range u.Fields() {
				if visit(f.Type()) {
					return true
				}
			}
		}
		return false
	}
	return visit(t)
}
