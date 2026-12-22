package slotgen

import (
	"slices"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/ownership"
)

// StoredAllocation returns the instruction that allocates the value a slot
// store puts in, or nil when the value does not come from one in this function.
func StoredAllocation(store ssa.Instruction) ssa.Instruction {
	var v ssa.Value
	switch x := store.(type) {
	case *ssa.Store:
		v = x.Val
	case *ssa.MapUpdate:
		v = x.Value
	}
	for {
		sl, ok := v.(*ssa.Slice)
		if !ok {
			break
		}
		v = sl.X
	}
	switch x := v.(type) {
	case *ssa.MakeSlice:
		return x
	case *ssa.Alloc:
		return x
	case *ssa.Call:
		if builtinName(&x.Call) == "append" {
			return x
		}
	}
	return nil
}

// obligationOf names what each blocker of this package leaves open.
var obligationOf = map[string]string{
	ReaderReturns: ownership.OldValueDead, ReaderRetains: ownership.OldValueDead, ReaderUnknown: ownership.OldValueDead,
	SurvivingReader: ownership.OldValueDead, ConcurrentAccess: ownership.OldValueDead,
	ValueBorrowed: ownership.OwnedStorage, ValueUnknown: ownership.OwnedStorage, ValueAliased: ownership.OwnedStorage, ForeignStorage: ownership.OwnedStorage,
	ContainerEscapes: ownership.NoPublication, ContainerCopied: ownership.NoRetention, ReflectReach: ownership.NoUnknownEffect,
}

// Obligations are what this package answers for beyond the shared facts:
// order, ownership of the stored values, and the supported subset.
func (s *Site) Obligations() []ownership.Obligation {
	out := []ownership.Obligation{{Name: ownership.OldValueDead, Proof: "slot_reader_order"}, {Name: ownership.OwnedStorage, Proof: "fresh_stores_only"}, {Name: "supported_slot"}}
	for _, b := range s.Blockers {
		name := obligationOf[b.Code]
		if name == "" {
			name = "supported_slot"
		}
		i := slices.IndexFunc(out, func(o ownership.Obligation) bool { return o.Name == name })
		if i < 0 {
			i, out = len(out), append(out, ownership.Obligation{Name: name})
		}
		out[i].Proof = ""
		out[i].Blockers = append(out[i].Blockers, ownership.Blocker{Name: b.Code, Source: "slotgen", Position: s.Position})
	}
	return out
}
