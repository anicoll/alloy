package region

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

func (fa *funcAnalysis) retention(p *Plan, lines map[*node]int, releaseLine int, releasePos string) {
	if len(lines) == 0 || releaseLine == 0 {
		return
	}
	ret := &Retention{RegionRelease: releasePos}
	sum := 0
	for _, l := range lines {
		gap := releaseLine - l
		if gap < 0 {
			gap = 0
		}
		if gap > ret.MaxGapLines {
			ret.MaxGapLines = gap
		}
		sum += gap
	}
	ret.MeanGapLines = float64(sum) / float64(len(lines))
	p.Retention = ret
}

func decline(p *Plan, cat, code, detail, pos string) {
	p.Declines = append(p.Declines, Decline{Category: cat, Code: code, Detail: detail, Position: pos})
}

// derive turns the assessment into independent properties, obligations and
// a transformation decision.
func (fa *funcAnalysis) derive(p *Plan, a *assessment, concurrent, unknownCall bool) {
	pr := &p.Properties
	scope := p.Lifetime.Scope

	// Ownership closure: every member is reachable only through the roots.
	// A static cycle neither establishes nor refutes this.
	if !a.spans && !a.taken && len(a.childEsc) == 0 {
		pr.OwnershipClosure = Proven
	}

	// Lifetime safety.
	switch {
	case a.spans || a.taken || len(a.childEsc) > 0 || concurrent || unknownCall:
		pr.LifetimeSafety = Unknown
	case scope == ScopeUnbounded:
		// The region lives as long as its holder: safe, never reclaimed.
		pr.LifetimeSafety = Proven
	case scope == ScopeLoopCarried || scope == ScopeUnknown:
		pr.LifetimeSafety = Unknown
	case scope == ScopeReturned:
		pr.LifetimeSafety = Conditional
	case len(p.Assumptions) > 0:
		pr.LifetimeSafety = Conditional
	default:
		pr.LifetimeSafety = Proven
	}

	// Bounded retention and reclamation progress.
	switch scope {
	case ScopeIteration, ScopeFunction:
		if pr.LifetimeSafety == Unknown {
			break
		}
		pr.BoundedRetention = Proven
		pr.ReclamationProgress = Proven
		if pr.LifetimeSafety == Conditional {
			pr.BoundedRetention, pr.ReclamationProgress = Conditional, Conditional
		}
	case ScopeReturned:
		pr.BoundedRetention, pr.ReclamationProgress = Conditional, Conditional
	}

	// Slot replacement: a region that outlives its loop while the loop
	// overwrites its entries would retain every historical value.
	if len(a.replaced) > 0 {
		pr.BoundedRetention, pr.ReclamationProgress = Unknown, Unknown
	}

	// Obligations.
	ob := func(code, status, detail string) {
		p.Obligations = append(p.Obligations, Obligation{Code: code, Status: status, Detail: detail})
	}
	statusOf := func(prop string) string {
		switch prop {
		case Proven:
			return "satisfied"
		case Conditional:
			return "conditional"
		}
		return "failed"
	}
	ob("ownership_closure", statusOf(pr.OwnershipClosure), closureDetail(a))
	ob("no_surviving_external_access", statusOf(pr.LifetimeSafety), aliasDetail(p))
	borrowed := "satisfied"
	for _, b := range p.Borrowed {
		if b.Valid != "satisfied" {
			borrowed = "pending"
		}
	}
	if len(p.Borrowed) == 0 {
		ob("borrowed_reference_safety", "satisfied", "no borrowed external storage")
	} else {
		ob("borrowed_reference_safety", borrowed, fmt.Sprintf("%d borrowed reference(s); parameters and globals outlive a function-scoped region", len(p.Borrowed)))
	}
	if concurrent {
		ob("concurrency_safety", "failed", "region storage reaches a goroutine, channel or closure; concurrent regions are classified conservatively")
	} else {
		ob("concurrency_safety", "satisfied", "no goroutine, channel or closure receives region storage")
	}
	if a.pointerFree {
		ob("runtime_compatibility", "satisfied", "all members are pointer-free: the collector never needs to scan them, so reuse cannot hide a pointer")
	} else {
		ob("runtime_compatibility", "pending", "members contain pointers; reuse needs a documented GC compatibility strategy (LIMITATIONS.md §12)")
	}
	ob("exceptional_control_flow", "pending", "reuse is reset at the next region creation, so a panic, early return or defer leaves storage to the collector; the transformation backend must preserve this")
	switch pr.ReclamationProgress {
	case Proven:
		ob("reclamation_progress", "satisfied", "region ends at "+releaseKind(p))
	case Conditional:
		ob("reclamation_progress", "conditional", "progress depends on callers releasing the returned aggregate or on listed assumptions")
	default:
		ob("reclamation_progress", "failed", "no bounded release point is established")
	}
	if len(p.Cycles) > 0 {
		st := "satisfied"
		if pr.OwnershipClosure != Proven || pr.LifetimeSafety == Unknown {
			st = "failed"
		}
		ob("cycle_independent_checks", st, "a static cycle is not evidence of closure; the escape and alias checks above decide")
	}

	// Declines.
	// One for each kind of escape: ExternalAliases has the members.
	for _, e := range firstOfKind(a.childEsc) {
		decline(p, CatEscapingChild, "child_"+e.kind, "a child allocation escapes the root: "+e.detail, e.pos)
	}
	for _, e := range firstOfKind(a.rootEsc) {
		switch e.kind {
		case escGoroutine, escChannel, escClosure:
			decline(p, CatConcurrentAlias, e.kind, e.detail, e.pos)
		case escUnknown, escRetains:
			decline(p, CatUnknownCall, e.kind, e.detail, e.pos)
		case escGlobal, escParamMem, escMap, escBoxedStore:
			decline(p, CatUnboundedRetain, e.kind, "the region is reachable from "+e.detail+", so it lives as long as that holder", e.pos)
		default:
			decline(p, CatExternalAlias, e.kind, e.detail, e.pos)
		}
	}
	var replaced []string
	replaced, p.Omitted.SlotReplacement = firstOf(a.replaced, maxListed)
	for _, r := range replaced {
		decline(p, CatUnboundedRetain, "slot_replacement", r+": a region-wide release would retain every historical value; per-slot reuse or ownership replacement needs different machinery", "")
	}
	var carried []string
	carried, p.Omitted.LoopCarried = firstOf(a.carried, maxListed)
	for _, c := range carried {
		decline(p, CatLoopCarried, "loop_carried", c, "")
	}
	if a.spans {
		decline(p, CatSpansRegions, "shared_member", "a member is reachable from more than one ownership root", "")
	}
	switch scope {
	case ScopeReturned:
		decline(p, CatReturnedFromHere, "returned_aggregate", "the aggregate is returned: its lifetime is decided by callers (see consumer regions)", "")
	case ScopeUnknown:
		if len(p.Declines) == 0 {
			decline(p, CatNotReclaimable, "unknown_lifetime", "no bounded lifetime could be established", "")
		}
	}

	// Eligibility of the restricted backend (pointer-free cohorts).
	if (scope == ScopeIteration || scope == ScopeFunction) && pr.OwnershipClosure == Proven && pr.LifetimeSafety != Unknown && pr.BoundedRetention != Unknown && pr.ReclamationProgress != Unknown {
		if !a.pointerFree {
			decline(p, CatPointerRegion, "pointer_members", "members contain pointers; the restricted experiment reuses pointer-free storage only", "")
		} else if scope != ScopeIteration {
			decline(p, CatNoRelease, "function_scope", "the restricted experiment resets storage per loop iteration only", "")
		} else {
			pr.Eligibility = Eligible
			p.Strategy = "region_reuse"
			if pr.LifetimeSafety == Conditional {
				pr.Eligibility = EligibleConditional
			}
		}
	}
	sort.SliceStable(p.Declines, func(i, j int) bool {
		if p.Declines[i].Category != p.Declines[j].Category {
			return p.Declines[i].Category < p.Declines[j].Category
		}
		return p.Declines[i].Position < p.Declines[j].Position
	})
}

func firstOfKind(es []escape) []escape {
	var out []escape
	for _, e := range es {
		if !slices.ContainsFunc(out, func(x escape) bool { return x.kind == e.kind }) {
			out = append(out, e)
		}
	}
	return out
}

func releaseKind(p *Plan) string {
	if len(p.Releases) > 0 {
		return p.Releases[0].Kind
	}
	return "its scope"
}

func closureDetail(a *assessment) string {
	switch {
	case a.spans:
		return "a member is reachable from more than one root"
	case len(a.childEsc) > 0:
		return "a child allocation is referenced from outside the region"
	case a.taken:
		return "something else that runs gets at a root and may keep a child"
	}
	return "every member is reachable only through the region roots"
}

func aliasDetail(p *Plan) string {
	if len(p.ExternalAliases) == 0 {
		return "no external reference outlives the region"
	}
	kinds := map[string]bool{}
	for _, a := range p.ExternalAliases {
		kinds[a.Kind] = true
	}
	var ks []string
	for k := range kinds {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return "external references: " + strings.Join(ks, ", ")
}

// linkProducers resolves consumer regions (fresh results of in-scope
// callees) against the regions the callee returns.
func linkProducers(rep *Report, consumers []*pendingConsumer) {
	byFn := map[string][]*Plan{}
	for i := range rep.Regions {
		p := &rep.Regions[i]
		if p.Lifetime.Scope == ScopeReturned {
			byFn[p.Function] = append(byFn[p.Function], p)
		}
	}
	byID := map[string]*Plan{}
	for i := range rep.Regions {
		byID[rep.Regions[i].ID] = &rep.Regions[i]
	}
	for _, c := range consumers {
		prods := byFn[c.fn]
		p := byID[c.id]
		if p == nil {
			continue
		}
		for _, pp := range prods {
			p.Producers = append(p.Producers, pp.ID)
		}
		sort.Strings(p.Producers)
		if len(prods) == 0 {
			continue
		}
		closure := Proven
		pointerFree := true
		for _, pp := range prods {
			if pp.Properties.OwnershipClosure != Proven {
				closure = Unknown
			}
			for _, m := range pp.Members {
				m.Role = RoleMember
				m.Multiplicity = MultiplicityMany
				p.Members = append(p.Members, m)
				if !m.PointerFree {
					pointerFree = false
				}
			}
			p.Borrowed = append(p.Borrowed, pp.Borrowed...)
		}
		if closure == Unknown && p.Properties.OwnershipClosure == Proven {
			p.Properties.OwnershipClosure = Unknown
			p.Obligations = append(p.Obligations, Obligation{Code: "producer_closure", Status: "failed", Detail: "the callee's returned aggregate is not ownership-closed"})
		}
		if !pointerFree {
			p.Obligations = append(p.Obligations, Obligation{Code: "producer_members", Status: "pending", Detail: "members come from the callee and contain pointers"})
		}
	}
}
