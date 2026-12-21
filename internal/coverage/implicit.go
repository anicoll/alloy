package coverage

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// Escape statuses of an implicit allocation operation.
const (
	// ImplicitHeap: the compiler reports it allocated on the heap.
	ImplicitHeap = "heap"
	// ImplicitStack: the compiler keeps it off the heap, so no profiled
	// cost is joined to it.
	ImplicitStack = "stack"
	// ImplicitUnverified: no diagnostics were supplied, or none settles
	// it. It is never counted as a heap allocation.
	ImplicitUnverified = "unverified"
)

// ImplicitAttribution is one implicit allocation operation with its escape
// status and joined profile cost. It is never eligible for any rewrite.
type ImplicitAttribution struct {
	ID             string   `json:"id"`
	Class          string   `json:"class"`
	Function       string   `json:"function"`
	Position       string   `json:"position,omitempty"`
	PositionSource string   `json:"position_source"`
	InLoop         bool     `json:"in_loop"`
	Escape         string   `json:"escape"`
	Diagnostics    []string `json:"escape_diagnostics,omitempty"`
	Objects        int64    `json:"objects"`
	Bytes          int64    `json:"bytes"`
}

// ImplicitSummary totals one class.
type ImplicitSummary struct {
	Class      string `json:"class"`
	Sites      int    `json:"sites"`
	Heap       int    `json:"heap"`
	Stack      int    `json:"stack"`
	Unverified int    `json:"unverified"`
	Objects    int64  `json:"objects"`
	Bytes      int64  `json:"bytes"`
}

// ImplicitExclusionCount counts operations of a class known not to
// allocate, for one reason.
type ImplicitExclusionCount struct {
	Class  string `json:"class"`
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

// ImplicitInventory is the implicit allocation section of a report.
type ImplicitInventory struct {
	Sites    []ImplicitAttribution    `json:"sites"`
	Summary  []ImplicitSummary        `json:"summary"`
	Excluded []ImplicitExclusionCount `json:"excluded"`
}

// ClassifyImplicit gives each implicit site its escape status from the
// compiler diagnostics. explicit holds the positions of the analysed
// allocation sites, whose diagnostics are not evidence about an implicit
// operation on the same line.
//
// Only closures and boxing are proven off the heap by "does not escape".
// A non-escaping append, concatenation or conversion still allocates on the
// heap when it outgrows the compiler's fixed stack buffer.
func ClassifyImplicit(prog *load.Program, sites []*flow.ImplicitSite, explicit []string, diags []EscapeDiagnostic) []ImplicitAttribution {
	base := prog.Options.Dir
	if base == "" {
		base, _ = os.Getwd()
	}
	base, _ = filepath.Abs(base)
	type lineKey struct {
		file string
		line int
	}
	byLine := map[lineKey][]EscapeDiagnostic{}
	for _, d := range diags {
		if d.Kind != EscapeHeap && d.Kind != EscapeNoEscape {
			continue
		}
		f := d.Path
		if f == "" {
			f = d.File
		}
		if !filepath.IsAbs(f) {
			f = filepath.Join(base, f)
		}
		k := lineKey{filepath.Clean(f), d.Line}
		byLine[k] = append(byLine[k], d)
	}
	explicitAt := map[string]bool{}
	for _, p := range explicit {
		explicitAt[p] = true
	}
	out := make([]ImplicitAttribution, 0, len(sites))
	for _, s := range sites {
		a := ImplicitAttribution{
			ID: s.ID, Class: s.Class, Function: s.Function.String(), Position: s.Position,
			PositionSource: s.PositionSource, InLoop: s.InLoop, Escape: ImplicitUnverified,
		}
		heap, noEscape := false, false
		for _, d := range byLine[lineKey{filepath.Clean(s.Key.File), s.Key.Line}] {
			if !diagnosticDescribes(s, d) || explicitAt[s.Key.File+":"+strconv.Itoa(d.Line)+":"+strconv.Itoa(d.Col)] {
				continue
			}
			a.Diagnostics = append(a.Diagnostics, d.Message)
			heap = heap || d.Kind == EscapeHeap
			noEscape = noEscape || d.Kind == EscapeNoEscape
		}
		switch {
		case heap:
			a.Escape = ImplicitHeap
		case noEscape && (s.Class == flow.ImplicitClosure || s.Class == flow.ImplicitBoxing):
			a.Escape = ImplicitStack
		}
		out = append(out, a)
	}
	return out
}

// diagnosticDescribes reports whether d can be about s, given that both are
// on one line. Goroutine wrappers, defer records and map growth have no
// diagnostic of their own.
func diagnosticDescribes(s *flow.ImplicitSite, d EscapeDiagnostic) bool {
	msg := d.Message
	// The compiler's column for conversions and method values is within
	// one of the SSA column.
	near := d.Col-s.Key.Column <= 1 && s.Key.Column-d.Col <= 1
	switch s.Class {
	case flow.ImplicitClosure:
		return near
	case flow.ImplicitAppendGrowth:
		return near && strings.HasPrefix(msg, "append ")
	case flow.ImplicitStringConcat:
		return near && strings.Contains(msg, " + ")
	case flow.ImplicitStringConversion:
		return near && (strings.HasPrefix(msg, "string(") || strings.HasPrefix(msg, "([]byte)(") || strings.HasPrefix(msg, "([]rune)("))
	case flow.ImplicitBoxing:
		if s.PositionSource == flow.PositionInstruction {
			return near
		}
		// The column is the consumer's, not the operand's: any value
		// diagnostic on the line may be the operand.
		for _, prefix := range []string{"... argument", "func literal", "moved to heap", "make(", "new(", "&", "append "} {
			if strings.HasPrefix(msg, prefix) {
				return false
			}
		}
		return true
	}
	return false
}

func newImplicitInventory(sites []ImplicitAttribution, excluded []flow.ImplicitExclusion) *ImplicitInventory {
	inv := &ImplicitInventory{Sites: sites, Summary: []ImplicitSummary{}, Excluded: []ImplicitExclusionCount{}}
	byClass := map[string]*ImplicitSummary{}
	for _, s := range sites {
		sum := byClass[s.Class]
		if sum == nil {
			sum = &ImplicitSummary{Class: s.Class}
			byClass[s.Class] = sum
		}
		sum.Sites++
		switch s.Escape {
		case ImplicitHeap:
			sum.Heap++
		case ImplicitStack:
			sum.Stack++
		default:
			sum.Unverified++
		}
		sum.Objects += s.Objects
		sum.Bytes += s.Bytes
	}
	for _, c := range flow.ImplicitClasses {
		if sum := byClass[c]; sum != nil {
			inv.Summary = append(inv.Summary, *sum)
		}
	}
	counts := map[ImplicitExclusionCount]int{}
	for _, e := range excluded {
		counts[ImplicitExclusionCount{Class: e.Class, Reason: e.Reason}]++
	}
	for k, n := range counts {
		k.Count = n
		inv.Excluded = append(inv.Excluded, k)
	}
	sort.Slice(inv.Excluded, func(i, j int) bool {
		a, b := inv.Excluded[i], inv.Excluded[j]
		if a.Class != b.Class {
			return a.Class < b.Class
		}
		return a.Reason < b.Reason
	})
	return inv
}
