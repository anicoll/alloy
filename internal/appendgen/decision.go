package appendgen

import (
	"slices"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/loopown"
	"github.com/anicoll/alloy/internal/ownership"
)

// decider puts growth reuse to the shared ownership decision (issue #171).
type decider struct {
	ctx   *analysis.Context
	sites map[ssa.Instruction]*flow.ImplicitSite
}

// authorise keeps GrowthReuse eligible at c only if the shared decision
// authorises keeping the storage c grows. It never adds a strategy.
func (d *decider) authorise(site *Site, c *ssa.Call) {
	i := slices.Index(site.Eligible, GrowthReuse)
	if i < 0 {
		return
	}
	if d.sites == nil {
		d.sites = map[ssa.Instruction]*flow.ImplicitSite{}
		implicit, _ := d.ctx.Graph.ImplicitSites()
		for _, s := range implicit {
			if s.Class == flow.ImplicitAppendGrowth {
				d.sites[s.Instr] = s
			}
		}
	}
	group := chainOf(c)
	for _, ins := range group {
		site.Chain = append(site.Chain, d.ctx.Graph.Position(ins))
	}
	open := []ownership.Blocker{{Name: ownership.NoDecision, Source: ownership.SourceID, Position: site.Position}}
	if s := d.sites[c]; s != nil {
		own := ownership.Obligation{Name: "previous_generation_dead", Proof: "append_generations"}
		ans := loopown.For(d.ctx).Growth(s, group, "retain-growth-buffer", own)
		open = ans.Open
		// This analysis trusts no contract, so nothing downstream would name one.
		for _, code := range ans.Assumes {
			open = append(open, ownership.Blocker{Name: "assumption_not_accepted:" + code, Source: "ownership.contract", Position: site.Position})
		}
	}
	if len(open) == 0 {
		return
	}
	site.Eligible = slices.Delete(site.Eligible, i, i+1)
	for _, b := range open {
		x := Blocker{Strategy: GrowthReuse, Code: b.Name, Detail: loopown.Detail(b)}
		if !slices.Contains(site.Blockers, x) {
			site.Blockers = append(site.Blockers, x)
		}
	}
}

// chainOf returns the appends that grow the same variable as c: the ones whose
// destination is a result of another one, directly or through a merge. An
// append to a reslice of the buffer is not part of it.
func chainOf(c *ssa.Call) []ssa.Instruction {
	out := []ssa.Instruction{}
	seen := map[ssa.Value]bool{}
	var visit func(v ssa.Value)
	visit = func(v ssa.Value) {
		if seen[v] {
			return
		}
		switch x := v.(type) {
		case *ssa.Call:
			if !isAppend(x) {
				return
			}
			seen[v] = true
			out = append(out, x)
			visit(x.Call.Args[0])
		case *ssa.Phi:
			seen[v] = true
			for _, e := range x.Edges {
				visit(e)
			}
		default:
			return
		}
		for _, r := range *v.Referrers() {
			switch x := r.(type) {
			case *ssa.Phi:
				visit(x)
			case *ssa.Call:
				if isAppend(x) && x.Call.Args[0] == v {
					visit(x)
				}
			}
		}
	}
	visit(c)
	return out
}
