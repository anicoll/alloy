package main

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/nativetransform"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/reuse"
)

// What a run with a seeded fault says about the seed (issue #172). A seed that
// changes nothing gives the result of the run without it, and must not pass for
// a fault that no check noticed.

// unseeded analyses prog again without the fault in its analysis.
func unseeded(prog *load.Program) (*analysis.Context, error) {
	opts := prog.Options
	opts.Fault = ""
	again, err := load.Load(opts)
	if err != nil {
		return nil, fmt.Errorf("the run without the seed: %w", err)
	}
	return analysis.Build(again), nil
}

// faultText says what an analysis fault met in the program.
func faultText(seed string, g *flow.Graph) string {
	if fns := g.FaultFunctions(); len(fns) > 0 {
		return fmt.Sprintf("%s, which names %d function(s): %s", seed, len(fns), strings.Join(fns, ", "))
	}
	return fmt.Sprintf("%s, which kept %d value(s) from the analysis", seed, g.FaultHidden())
}

// releasePlan is what a native run releases or retires, and where.
type releasePlan struct {
	releases []nativetransform.PlannedRelease
	sites    []planSiteStatus
	appends  []nativetransform.PlannedAppend
	slots    []nativetransform.PlannedSlot
	reads    []nativetransform.PlannedSlotRead
	getters  []string
}

// build makes the plan of a mode, with the mutation if it is one of the plan
// itself.
func (p nativePlan) build(ctx *analysis.Context) (out releasePlan) {
	switch p.mode {
	case "analyser":
		out.releases = buildReleasePlanWith(ctx, toolVersion)
	case "reclaim":
		out.releases, out.sites, _ = buildReclaimReleasePlanWith(ctx, p.mutate)
	case "regions":
		out.releases, out.sites = buildRegionReleasePlanWith(ctx, p.mutate)
	case "generations":
		out.appends = buildAppendPlanWith(ctx, p.mutate)
	case "slots":
		out.slots, out.reads, out.getters = buildSlotPlanWith(ctx, p.mutate)
	}
	return out
}

// claims lists what the plan claims to be dead, or to stay in place. A native
// run can find nothing else wrong.
func (p releasePlan) claims() map[any]bool {
	out := map[any]bool{}
	for _, r := range p.releases {
		r.Rule = "" // says why, not what
		out[r] = true
	}
	for _, a := range p.appends {
		at := nativetransform.PlannedAppend{File: a.File, Line: a.Line, Col: a.Col}
		if a.RetirePrevious {
			out[[2]any{at, "retire"}] = true
		}
		if a.Unconditional {
			out[[2]any{at, "unconditional"}] = true
		}
		if a.Class != "" {
			out[[2]any{at, a.Class}] = true
		}
	}
	for _, s := range p.slots {
		if s.RetirePrevious {
			out[s] = true
		}
	}
	return out
}

// seedGap compares the seeded plan with the one without the seed and returns a
// gap if it makes no claim that the other lacks. The faults that the
// instrumentation or the tracker plants (before, after-call-N, PlanFaults) say
// so themselves.
func (p nativePlan) seedGap(prog *load.Program, ctx *analysis.Context, seeded releasePlan) (string, error) {
	switch {
	case p.analysisFault() != "":
		var err error
		if ctx, err = unseeded(prog); err != nil {
			return "", err
		}
	case !slices.Contains([]string{"early", "force", "retire", "retire-always"}, p.mutate):
		return "", nil
	}
	plain := nativePlan{mode: p.mode}.build(ctx).claims()
	for c := range seeded.claims() {
		if !plain[c] {
			return "", nil
		}
	}
	return fmt.Sprintf("the seeded plan %s adds nothing to the plan without the seed, so this run cannot show the fault", p.mutate), nil
}

// seedText is the line of a text report about the seeded plan, or "". Without a
// graph it says nothing about what an analysis fault met.
func (p nativePlan) seedText(g *flow.Graph) string {
	if p.mutate == "" {
		return ""
	}
	text := p.mutate
	if p.analysisFault() != "" && g != nil {
		text = faultText(p.mutate, g)
	}
	return "SEEDED PLAN, for verification only: " + text
}

// seededFault is what golife reuse says about a fault in the analysis.
type seededFault struct {
	Fault     string   `json:"fault"`
	Functions []string `json:"functions,omitempty"` // that drop_summary names
	// HiddenValues counts the values that drop_alias kept from the analysis.
	HiddenValues int `json:"hidden_values,omitempty"`
	// Changed compares with the run without the seed: changedSites,
	// changedRecords or changedNothing.
	Changed string `json:"changed"`
}

const (
	changedSites   = "sites"   // the report or the rewrite
	changedRecords = "records" // only the shared decision records of -decisions
	changedNothing = "nothing"
)

var changedText = map[string]string{
	changedSites:   "it changes the report or the rewrite",
	changedRecords: "it changes no decision and no rewrite here, only the records of -decisions",
	changedNothing: "it changes nothing: every decision and every record of -decisions is that of the run without the seed",
}

// changedBy compares the results with and without a seed. records gives the
// decision records of both and is asked only when the results are the same.
func changedBy(with, without *reuse.Result, records func() (with, without []ownership.Record, err error)) (string, error) {
	if !reflect.DeepEqual(with, without) {
		return changedSites, nil
	}
	x, y, err := records()
	if err != nil {
		return "", err
	}
	if !reflect.DeepEqual(x, y) {
		return changedRecords, nil
	}
	return changedNothing, nil
}
