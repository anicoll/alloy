package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/region"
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
	case d.ViolationsMatch && gaps == 0 && len(d.MatchedPositions)+len(d.ModelOnlyEvents)+len(d.NativeOnlyEvents) == 0:
		return "~ nothing was compared: no allocation events on either side; not an agreement"
	case d.ViolationsMatch && gaps > 0:
		return fmt.Sprintf("~ no violations observed within instrumented coverage; %d unsupported construct(s) unverified (%d native, %d model); not an agreement", gaps, d.NativeGaps, d.ModelGaps)
	case d.ViolationsMatch:
		return "✓ model and native agree"
	case d.Explained:
		return "~ UNVERIFIED: native-only violations are attributable to declared model gaps"
	}
	return "✓ no discrepancies observed within instrumented coverage"
}

// Verdicts of `verify -differential -format=json`.
const (
	verdictAgree           = "agree"
	verdictViolations      = "violations"
	verdictIncompleteGaps  = "incomplete_gaps"
	verdictNothingCompared = "nothing_compared"
)

// differentialVerdict folds a differential run into one value. A violation or
// discrepancy dominates; then an incomplete run, an unsupported construct or a
// gap in the model's execution (modelShortfalls, which model_gaps does not
// count), any of which leaves the absence of violations unverified.
func differentialVerdict(d *DifferentialResult, native *NativeReport, modelShortfalls int) string {
	switch {
	case len(d.Discrepancies) > 0 || len(d.ModelViolations) > 0 || len(d.NativeViolations) > 0 || len(native.Violations) > 0:
		return verdictViolations
	case native.Incomplete || d.ModelGaps+d.NativeGaps+modelShortfalls > 0:
		return verdictIncompleteGaps
	case len(d.MatchedPositions)+len(d.ModelOnlyEvents)+len(d.NativeOnlyEvents) == 0:
		return verdictNothingCompared
	}
	return verdictAgree
}

// regionQualifier says what a `regions` property line rests on: Alloy's own
// inference, with nothing independent run and nothing freed.
func regionQualifier(eligibility string, props ...string) string {
	cond := eligibility == region.EligibleConditional
	for _, p := range props {
		cond = cond || p == region.Conditional
	}
	if cond {
		return "(conditional on trusted assumptions; not independently checked; report only; nothing is freed)"
	}
	return "(inferred; not independently checked; report only; nothing is freed)"
}

// strategyNote qualifies a candidate strategy: it is a proposal, not an action.
func strategyNote(strategy string) string {
	if strings.HasSuffix(strategy, "_candidate") {
		return " " + reportOnlyNote
	}
	return ""
}
