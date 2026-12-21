package flow

import (
	"cmp"
	"maps"
	"slices"

	"golang.org/x/tools/go/ssa"
)

// SortedValues returns the keys of a value-keyed map (such as Trace.Values)
// in a stable order. Anything that can reach a report must not range over
// the map itself.
func SortedValues[T any](m map[ssa.Value]T) []ssa.Value {
	parent := func(v ssa.Value) string {
		if fn := v.Parent(); fn != nil {
			return fn.String()
		}
		return ""
	}
	return slices.SortedFunc(maps.Keys(m), func(a, b ssa.Value) int {
		return cmp.Or(
			cmp.Compare(parent(a), parent(b)),
			cmp.Compare(a.Pos(), b.Pos()),
			cmp.Compare(a.Name(), b.Name()),
		)
	})
}
