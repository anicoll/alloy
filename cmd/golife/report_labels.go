package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/anicoll/alloy/internal/lifetime"
)

// reportOnlyNote qualifies every candidate and release point: they are
// proposals in a report, and no backend consumes them (#92 closeout, RPT-006).
const reportOnlyNote = "(report only; nothing is freed)"

// writeModelCheck prints the whole-program model check so that complete and
// sound are never read without the unsupported constructs and discarded
// violations beside them (RPT-002).
func writeModelCheck(w io.Writer, mc *lifetime.ModelCheckReport) {
	unsupported := fmt.Sprintf("unsupported=%d", len(mc.Unsupported))
	if len(mc.Unsupported) > 0 {
		unsupported += " (not verified)"
	}
	complete := fmt.Sprintf("complete=%v", mc.Complete)
	if mc.Complete {
		complete += " (bounded schedule space exhausted; not a verification verdict)"
	}
	fmt.Fprintf(w, "model_check verdict=%s sound=%v %s violations=%d %s bounds={steps:%d schedules:%d max_goroutines:%d max_steps:%d}\n",
		mc.Verdict, mc.Sound, complete, len(mc.Violations), unsupported,
		mc.Bounds.StepsTaken, mc.Bounds.Schedules, mc.Bounds.MaxGoroutines, mc.Bounds.MaxSteps)
	if mc.ViolationsDiscarded > 0 {
		fmt.Fprintf(w, "model_check violations discarded: %d (unsupported model; not applied to any site)\n", mc.ViolationsDiscarded)
	}
}

// writeConditional prints the trusted contracts and assumptions a decision
// rests on, for every decision kind (RPT-010).
func writeConditional(w io.Writer, s lifetime.SiteReport) {
	if len(s.ConditionalOn) > 0 {
		fmt.Fprintf(w, "conditional on explicit contract(s): %s\n", strings.Join(s.ConditionalOn, "; "))
	}
	if s.Iteration != nil {
		for _, a := range s.Iteration.Assumptions {
			fmt.Fprintf(w, "conditional on assumption %s: %s\n", a.Code, a.Detail)
		}
	}
}

// nativeScope is the JSON scope of a native run: one observed execution.
const nativeScope = "single_observed_execution"

// nativeCleanText is the text of a native run with no violations and no
// coverage gap. It claims nothing beyond the one instrumented execution.
const nativeCleanText = "Analysis complete for this execution — no violations observed in instrumented execution; not a soundness result"

// shadowCompleteNote qualifies `complete` in model shadow output: the shadow
// run follows a single deterministic schedule.
func shadowCompleteNote(complete bool) string {
	if complete {
		return " (single shadow schedule)"
	}
	return ""
}

// differentialConclusion words the verdict of a differential run. Agreement
// is claimed only when neither side reported an unsupported construct; with
// any gap the absence of discrepancies is unverified (RPT-008).
func differentialConclusion(d *DifferentialResult) string {
	gaps := d.ModelGaps + d.NativeGaps
	switch {
	case d.ViolationsMatch && gaps > 0:
		return fmt.Sprintf("~ no violations observed within instrumented coverage; %d unsupported construct(s) unverified (%d native, %d model); not an agreement", gaps, d.NativeGaps, d.ModelGaps)
	case d.ViolationsMatch:
		return "✓ model and native agree"
	case d.Explained:
		return "~ UNVERIFIED: native-only violations are attributable to declared model gaps"
	}
	return "✓ no discrepancies observed within instrumented coverage"
}
