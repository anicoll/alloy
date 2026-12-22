package main

import (
	"fmt"
	"io"

	"github.com/anicoll/alloy/internal/coverage"
)

// printReclamation renders the issue #128 feasibility section of
// `golife coverage -reclamation`.
func printReclamation(w io.Writer, rc *coverage.Reclamation) {
	fmt.Fprintf(w, "\nDeterministic reclamation feasibility (weighted by %s)\n", rc.WeightedBy)
	fmt.Fprintf(w, "%s\n", rc.Note)
	fmt.Fprintf(w, "Baseline heap allocation                 sites=%d objects=%d bytes=%d\n", rc.Baseline.Sites, rc.Baseline.Objects, rc.Baseline.Bytes)
	fmt.Fprintf(w, "Outside the heap baseline (compiler)     sites=%d\n", rc.OutsideHeap.Sites)
	row := func(c coverage.ClassWeight) {
		g := ""
		if c.Group != "" {
			g = " [" + c.Group + "]"
		}
		fmt.Fprintf(w, "  %-38s %5.1f%% sites=%d bytes=%d%s\n", c.Class, c.Share*100, c.Weight.Sites, c.Weight.Bytes, g)
	}
	fmt.Fprintln(w, "Primary class (mutually exclusive)")
	for _, c := range rc.Primary {
		row(c)
	}
	fmt.Fprintln(w, "Evidence")
	for _, c := range rc.Evidence {
		row(c)
	}
	fmt.Fprintf(w, "Independently evaluated (model checker)  sites=%d bytes=%d\n", rc.IndependentlyEvaluated.Sites, rc.IndependentlyEvaluated.Bytes)
	fmt.Fprintln(w, "Unresolved lifetime, by primary blocker")
	for _, c := range rc.Blockers {
		row(c)
	}
	fmt.Fprintln(w, "Hypothetical strategies (not implemented or proven)")
	for _, s := range rc.Strategies {
		extra := ""
		if s.Applicable != nil {
			extra = fmt.Sprintf(" program qualifies: %v", *s.Applicable)
		}
		fmt.Fprintf(w, "  %-3s %-52s %5.1f%%%s\n", s.ID, s.Name, s.Share*100, extra)
	}
}
