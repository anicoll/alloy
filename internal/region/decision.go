package region

import (
	"slices"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/loopown"
	"github.com/anicoll/alloy/internal/ownership"
)

// authorise keeps a cohort eligible only if the shared ownership decision
// (issue #171) authorises carving every allocation in it from one slab. It can
// only take eligibility away. A member still needs the bytes decision of its
// own plan before a backend rewrites it.
//
// A member that is not an allocation site, such as the result of a call, is
// never carved from the slab, so there is nothing to decide about it.
func authorise(ctx *analysis.Context, rep *Report) {
	var sites map[string]*flow.AllocSite
	for i := range rep.Regions {
		p := &rep.Regions[i]
		if p.Kind != KindCohort || p.Properties.Eligibility == Declined {
			continue
		}
		if sites == nil {
			sites = map[string]*flow.AllocSite{}
			for _, s := range ctx.AllocSites() {
				sites[s.ID] = s
			}
		}
		var open []ownership.Blocker
		for _, m := range p.Members {
			s := sites[m.Site]
			if s == nil {
				continue
			}
			own := ownership.Obligation{Name: "cohort_in_one_iteration", Proof: "region_closure"}
			ans := loopown.For(ctx).Allocation(s, ownership.Regions, "carve-from-cohort-slab", own)
			for _, b := range ans.Open {
				if !slices.ContainsFunc(open, func(x ownership.Blocker) bool { return x.Name == b.Name && x.Position == b.Position }) {
					open = append(open, b)
				}
			}
			for _, code := range ans.Assumes {
				if !slices.Contains(p.Assumptions, code) {
					p.Assumptions = append(p.Assumptions, code)
				}
				p.Properties.Eligibility = EligibleConditional
			}
		}
		if len(open) == 0 {
			continue
		}
		p.Properties.Eligibility, p.Strategy = Declined, "retain_gc"
		for _, b := range open {
			decline(p, categoryOf(b.Name), b.Name, loopown.Detail(b), b.Position)
		}
	}
}

func categoryOf(blocker string) string {
	switch blocker {
	case ownership.Captured, ownership.Spawned, ownership.CalleeSpawns, "closure_capture_escape", "channel_reference_transfer", "select_participation":
		return CatConcurrentAlias
	case "dynamic_call", "unmodelled_callee", ownership.CalleeRetains, ownership.CalleeUnknown, ownership.SummaryNotConverged, "analysis_limit_exceeded",
		ownership.CallersNotAnalysed, ownership.ExternalContract, loopown.InstantiationNotAnalysed, loopown.TestsNotAnalysed, loopown.TestFilesChangeCallee:
		return CatUnknownCall
	}
	return CatExternalAlias
}
