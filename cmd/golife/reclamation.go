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
	for _, c := range rc.Primary {
		if c.Class == coverage.ReclaimStackEligible && c.Weight.Sites > 0 {
			fmt.Fprintf(w, "  of which only guessed to be on stack   sites=%d (%s: no compiler verdict)\n", c.Weight.Sites, c.Class)
		}
	}
	if rc.UnverifiedImplicitSites > 0 {
		fmt.Fprintf(w, "Not accounted for                        %d implicit operations may allocate: no compiler verdict and no profiled bytes of their own\n", rc.UnverifiedImplicitSites)
	}
	fmt.Fprintf(w, "Outside the heap baseline                sites=%d\n", rc.OutsideHeap.Sites)
	for _, c := range rc.OutsideHeapClasses {
		fmt.Fprintf(w, "  %-38s sites=%d\n", c.Class, c.Weight.Sites)
	}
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
	share := func(x coverage.Weight) float64 {
		switch {
		case rc.WeightedBy == "bytes" && rc.Baseline.Bytes > 0:
			return 100 * float64(x.Bytes) / float64(rc.Baseline.Bytes)
		case rc.WeightedBy != "bytes" && rc.Baseline.Sites > 0:
			return 100 * float64(x.Sites) / float64(rc.Baseline.Sites)
		}
		return 0
	}
	fmt.Fprintf(w, "Candidate retirement, unconditional      %5.1f%% sites=%d bytes=%d\n", share(rc.CandidateRetirement), rc.CandidateRetirement.Sites, rc.CandidateRetirement.Bytes)
	fmt.Fprintf(w, "Candidate retirement, contract-dependent %5.1f%% sites=%d bytes=%d\n", share(rc.CandidateRetirementConditional), rc.CandidateRetirementConditional.Sites, rc.CandidateRetirementConditional.Bytes)
	fmt.Fprintf(w, "Candidate boundary, bound not shown      %5.1f%% sites=%d bytes=%d (regions; in neither total above)\n", share(rc.CandidateRetirementIncomplete), rc.CandidateRetirementIncomplete.Sites, rc.CandidateRetirementIncomplete.Bytes)
	fmt.Fprintln(w, "Candidates are inferred boundaries; none authorises reclamation")
	fmt.Fprintln(w, "Outstanding obligations (a site can carry several, so rows overlap)")
	for _, c := range rc.Obligations {
		row(c)
	}
	if n := len(rc.AmbiguousLines); n > 0 {
		fmt.Fprintf(w, "Lines with several allocations           %d\n", n)
		fmt.Fprintf(w, "  one candidate left by the compiler     %5.1f%% bytes=%d (counted at that site)\n", share(rc.AmbiguousResolved), rc.AmbiguousResolved.Bytes)
		fmt.Fprintf(w, "  same class whichever site it was       %5.1f%% bytes=%d (counted in that class; the site stays ambiguous)\n", share(rc.AmbiguousClassKnown), rc.AmbiguousClassKnown.Bytes)
		var other coverage.Weight
		for _, l := range rc.AmbiguousLines {
			if len(l.Unaccounted) > 0 {
				other.Bytes += l.Bytes
			}
		}
		fmt.Fprintf(w, "  beside something that is no site       %5.1f%% bytes=%d (left unmatched)\n", share(other), other.Bytes)
		fmt.Fprintf(w, "  a lifetime withheld for that           %5.1f%% bytes=%d (in the figures above)\n", share(rc.LifetimeWithheld), rc.LifetimeWithheld.Bytes)
	}
	if len(rc.Unattributed) > 0 {
		fmt.Fprintln(w, "Unmatched allocation, by cause")
		for _, c := range rc.Unattributed {
			row(c)
		}
	}
	fmt.Fprintln(w, "No established lifetime, by primary blocker (unresolved, runtime-assisted, implicit and unmatched)")
	for _, c := range rc.Blockers {
		row(c)
	}
	fmt.Fprintln(w, "All contributing blockers (rows overlap)")
	for _, c := range rc.ContributingCodes {
		row(c)
	}
	fmt.Fprintln(w, "Hypothetical strategies (not implemented or proven)")
	for _, s := range rc.Strategies {
		extra := ""
		if s.Applicable != nil {
			extra = fmt.Sprintf(" program qualifies: %v", *s.Applicable)
			for _, g := range s.Unestablished {
				extra += "; not established: " + g
			}
		}
		fmt.Fprintf(w, "  %-3s %-52s %5.1f%%%s\n", s.ID, s.Name, s.Share*100, extra)
	}
}
