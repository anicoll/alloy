package coverage

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/publish"
	"github.com/anicoll/alloy/internal/reclaim"
)

// Weight is an allocation-weighted quantity: static sites, profiled objects
// and profiled bytes. Without a profile only Sites is meaningful.
type Weight struct {
	Sites   int   `json:"sites"`
	Objects int64 `json:"objects"`
	Bytes   int64 `json:"bytes"`
}

func (w *Weight) add(a SiteAttribution) {
	w.Sites++
	w.Objects += a.Objects
	w.Bytes += a.Bytes
}

// Stage is one step of the reclamation pipeline. Stages narrow: each counts
// the heap allocation weight that reached that step. Static, conditional and
// native-observed evidence are separate rows because they mean different
// things: conditional eligibility depends on listed assumptions, and a
// native observation is evidence from executed paths, not a proof.
type Stage struct {
	Name   string `json:"name"`
	Detail string `json:"detail"`
	Weight Weight `json:"weight"`
	// Share is Weight.Bytes (or Sites without a profile) over the baseline.
	Share float64 `json:"share"`
}

// Pipeline is the allocation-weighted funnel from every heap allocation to
// the automatically optimised ones, plus why the rest dropped out.
type Pipeline struct {
	Weighted string  `json:"weighted_by"` // bytes or sites
	Stages   []Stage `json:"stages"`
	// Rejections attributes every baseline allocation that was not
	// transformed to its primary decline category (issue §8 taxonomy).
	Rejections map[string]Weight `json:"rejections"`
	// NativeSource names the plan-verification file, empty if none was given.
	NativeSource string `json:"native_source,omitempty"`
}

// nativePlanStatus reads the plan_sites of a `golife run -shadow=native
// -plan=reclaim -format=json` report into allocation ID → native status.
func nativePlanStatus(path, root string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		PlanSites []struct {
			AllocationID string `json:"allocation_id"`
			Native       string `json:"native"`
		} `json:"plan_sites"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("native plan report %s: %w", path, err)
	}
	out := map[string]string{}
	for _, s := range doc.PlanSites {
		out[publish.Relative(s.AllocationID, root)] = s.Native
	}
	return out, nil
}

// buildPipeline classifies each heap site by how far its reclamation plan got.
// Plans derive from the caller's lifetime report over the shared
// context, so no second model check runs.
func buildPipeline(ctx *analysis.Context, rep *lifetime.Report, version string, attrs []SiteAttribution, profile *ProfileInfo, nativePath string) (*Pipeline, error) {
	root := ctx.Prog.ModuleRoot()
	var native map[string]string
	if nativePath != "" {
		var err error
		if native, err = nativePlanStatus(nativePath, root); err != nil {
			return nil, err
		}
	}
	plans := map[string]*reclaim.Plan{}
	for _, p := range reclaim.BuildFrom(rep, ctx, version).Plans {
		p := p
		plans[p.AllocationID] = &p
	}
	var baseline, understood, inferred, static, conditional, nativeStatic, nativeCond, eligible, eligibleCond, transformed, transformedCond Weight
	rej := map[string]Weight{}
	for _, a := range attrs {
		if !a.Heap || a.Category == CategoryStack {
			continue
		}
		baseline.add(a)
		p := plans[a.ID]
		isTransformed := a.Category == CategoryTransformed
		if a.Category != CategoryUnknown {
			understood.add(a)
		}
		if p != nil && (p.Strategy != reclaim.RetainGC || isTransformed) {
			inferred.add(a)
		}
		if p != nil {
			switch p.Verification.Static {
			case reclaim.StaticSatisfied:
				static.add(a)
				if native[publish.Relative(a.ID, root)] == reclaim.ObservedClean {
					nativeStatic.add(a)
				}
			case reclaim.StaticConditional:
				conditional.add(a)
				if native[publish.Relative(a.ID, root)] == reclaim.ObservedClean {
					nativeCond.add(a)
				}
			}
			if p.Eligible(false) {
				eligible.add(a)
			} else if p.Eligible(true) {
				eligibleCond.add(a)
			}
		}
		if isTransformed {
			if a.TransformedConditional {
				transformedCond.add(a)
			} else {
				transformed.add(a)
			}
			continue
		}
		cat := "no_decline_reported"
		if p != nil && len(p.Declines) > 0 {
			cat = p.Declines[0].Category
		} else if p != nil && p.Strategy != reclaim.RetainGC && !p.Eligible(true) {
			cat = "not_eligible"
		} else if p != nil && p.Eligible(true) {
			cat = "eligible_not_transformed"
		}
		w := rej[cat]
		w.add(a)
		rej[cat] = w
	}
	pl := &Pipeline{Weighted: "sites", Rejections: rej, NativeSource: nativePath}
	profiled := profile != nil && profile.AllocBytes > 0
	if profiled {
		pl.Weighted = "bytes"
	}
	share := func(w Weight) float64 {
		den, num := float64(baseline.Sites), float64(w.Sites)
		if profiled {
			// The whole profile, so allocation the analysis could not
			// attribute to a site (and stack-kept sites) keeps the baseline
			// below 100% instead of vanishing from the denominator.
			den, num = float64(profile.AllocBytes), float64(w.Bytes)
		}
		if den == 0 {
			return 0
		}
		return num / den
	}
	for _, s := range []struct {
		name, detail string
		w            Weight
	}{
		{"baseline", "attributed heap allocation not kept on the stack by the compiler (share is of the whole profile)", baseline},
		{"statically_understood", "analyser reached a decision other than unknown", understood},
		{"lifetime_inferred", "a reclamation strategy other than retain_gc was proposed", inferred},
		{"static_obligations_satisfied", "every obligation discharged without assumptions", static},
		{"conditional_obligations", "discharged only under listed trusted assumptions (not proof)", conditional},
		{"native_observed_static", "satisfied statically and observed clean in a native run (evidence, not proof)", nativeStatic},
		{"native_observed_conditional", "conditional and observed clean in a native run (does not discharge assumptions)", nativeCond},
		{"transformation_eligible", "backend may transform without accepting assumptions", eligible},
		{"transformation_eligible_with_assumptions", "backend may transform only if the user accepts the assumptions", eligibleCond},
		{"automatically_optimised", "rewritten by the transformer with no trusted assumption", transformed},
		{"automatically_optimised_with_assumptions", "rewritten by the transformer only because the user accepted a trusted assumption (not proof)", transformedCond},
	} {
		pl.Stages = append(pl.Stages, Stage{Name: s.name, Detail: s.detail, Weight: s.w, Share: share(s.w)})
	}
	return pl, nil
}

// SortedRejections returns rejection categories, heaviest first.
func (p *Pipeline) SortedRejections() []string {
	keys := make([]string, 0, len(p.Rejections))
	for k := range p.Rejections {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := p.Rejections[keys[i]], p.Rejections[keys[j]]
		if a.Bytes != b.Bytes {
			return a.Bytes > b.Bytes
		}
		if a.Sites != b.Sites {
			return a.Sites > b.Sites
		}
		return keys[i] < keys[j]
	})
	return keys
}
