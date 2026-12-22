package coverage

import (
	"go/types"
	"sort"
	"strings"

	"github.com/google/pprof/profile"

	"github.com/anicoll/alloy/internal/attribution"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
)

// Deterministic reclamation feasibility (issue #128).
//
// This is an analysis-only classification. It says which part of a program's
// heap allocation activity has a lifetime the analysis could bound, which
// would need runtime bookkeeping, and which stays unresolved. It is not
// optimisation coverage (which counts what a transformation rewrote), and it
// authorises nothing: a candidate release point is not permission to free
// memory, and no physical reclamation exists in Alloy.

// Primary reclamation classes. Every heap site has exactly one, so their
// weights add up without double counting. The two non-site rows (implicit
// operations and unmatched profile cost) complete the denominator.
const (
	ReclaimStackEligible      = "stack_eligible"
	ReclaimReusableStorage    = "reusable_storage"
	ReclaimUniqueOwner        = "unique_owner_lifetime"
	ReclaimTransferred        = "transferred_ownership"
	ReclaimBoundedBorrow      = "bounded_borrow_lifetime"
	ReclaimRegion             = "region_lifetime"
	ReclaimConditional        = "conditional_lifetime"
	ReclaimRuntimeBookkeeping = "runtime_bookkeeping_required"
	ReclaimUnresolved         = "unresolved_lifetime"
	ReclaimImplicit           = "implicit_allocation"
	ReclaimUnmatched          = "unmatched_allocation"
	// ReclaimAlreadyEliminated is outside the heap baseline: the compiler
	// already keeps these sites off the heap.
	ReclaimAlreadyEliminated = "already_eliminated"
)

var reclaimOrder = []string{
	ReclaimStackEligible, ReclaimReusableStorage, ReclaimUniqueOwner, ReclaimTransferred,
	ReclaimBoundedBorrow, ReclaimRegion, ReclaimConditional, ReclaimRuntimeBookkeeping,
	ReclaimUnresolved, ReclaimImplicit, ReclaimUnmatched,
}

// Evidence classes, from strongest to none. Conditional evidence is never
// merged with unconditional evidence.
const (
	EvidenceModelChecked  = "independently_model_checked"
	EvidenceStatic        = "static_unconditional"
	EvidenceConditional   = "static_conditional"
	EvidenceIncomplete    = "static_incomplete"
	EvidenceNone          = "none"
	EvidenceNotApplicable = "not_applicable"
)

// Blocker groups (issue #128 section 6).
const (
	GroupImplementation = "missing_compiler_implementation"
	GroupPrecision      = "missing_analysis_precision"
	GroupDependency     = "missing_dependency_information"
	GroupVerification   = "missing_verification_capability"
	GroupAssumption     = "documented_external_assumption"
	GroupDynamic        = "dynamic_information_unavailable_statically"
	GroupSemantic       = "semantic_limitation_of_ownership_strategy"
)

// blockerMap maps analyser reason codes and iteration decline categories to
// the issue's blocker taxonomy and group. Codes not listed fall back to
// model_unsupported, so an unmapped reason stays visible.
var blockerMap = map[string][2]string{
	"dynamic_call":               {"unknown_interface_target", GroupPrecision},
	"interface_box":              {"unresolved_pointer_alias", GroupPrecision},
	"closure_capture_escape":     {"unresolved_pointer_alias", GroupPrecision},
	"append_may_replace":         {"unresolved_pointer_alias", GroupPrecision},
	"unmodelled_callee":          {"unknown_call_effect", GroupDependency},
	"prints_reference":           {"unknown_call_effect", GroupDependency},
	"returned_to_unknown_caller": {"cross_package_retention", GroupDependency},
	"unmodelled_builtin":         {"incomplete_frontend", GroupImplementation},
	"unmodelled_use":             {"incomplete_frontend", GroupImplementation},
	"store_escape":               {"shared_mutable_state", GroupSemantic},
	"store_to_map":               {"shared_mutable_state", GroupSemantic},
	"channel_reference_transfer": {"channel_ownership_unknown", GroupPrecision},
	"alias_stored":               {"shared_mutable_state", GroupSemantic},
	"returned":                   {"cross_package_retention", GroupDependency},
	"select_participation":       {"channel_ownership_unknown", GroupPrecision},
	"deferred_use":               {"unresolved_panic_cleanup", GroupImplementation},
	"panic_escape":               {"unresolved_panic_cleanup", GroupImplementation},
	"spawn_in_sync_callee":       {"unjoined_goroutine", GroupPrecision},
	"analysis_limit_exceeded":    {"analysis_limit", GroupPrecision},
	"model_checker_violation":    {"model_checker_violation", GroupVerification},
	// failed check conditions, used only when no root cause is reported
	"terminal_release_point":      {"no_release_point_found", GroupPrecision},
	"waitgroup_join_proof_failed": {"unjoined_goroutine", GroupPrecision},
	"not_in_loop":                 {"model_unsupported", GroupImplementation},
	"supported_site_kind":         {"incomplete_frontend", GroupImplementation},
	"no_deferred_or_panic_use":    {"unresolved_panic_cleanup", GroupImplementation},
	"spawn_not_in_loop":           {"unjoined_goroutine", GroupPrecision},
	"unique_spawn_transfer":       {"unjoined_goroutine", GroupPrecision},
	"no_parent_alias_after_spawn": {"unjoined_goroutine", GroupPrecision},
	"channel_transfer_proof":      {"channel_ownership_unknown", GroupPrecision},
	"single_result_transfer":      {"cross_package_retention", GroupDependency},
	// iterlife decline categories
	"loop_carried_alias":         {"unresolved_pointer_alias", GroupPrecision},
	"unknown_call_effect":        {"unknown_call_effect", GroupDependency},
	"unresolved_backing_storage": {"unresolved_pointer_alias", GroupPrecision},
	"unsupported_control_flow":   {"incomplete_frontend", GroupImplementation},
	"unresolved_panic_path":      {"unresolved_panic_cleanup", GroupImplementation},
	"unverified_contract":        {"unverified_contract", GroupAssumption},
	"observable_identity":        {"shared_mutable_state", GroupSemantic},
	"concurrent_surviving_alias": {"unjoined_goroutine", GroupPrecision},
	"unsupported_transformation": {"model_unsupported", GroupImplementation},
}

// Causes that refine the "other" unmatched kind.
const (
	// causeReflection is storage package reflect creates for a type known
	// only at run time (reflect.New, MakeSlice, Value.Call, growth).
	causeReflection = "reflection"
	// causeOutOfScope is source in a package the analysis scope left out.
	causeOutOfScope = "outside_scope"
)

// analysedPackages is the set of packages the scope admitted, nil when the
// scope is not recorded.
func analysedPackages(prog *load.Program) map[string]bool {
	if prog.ScopeResult == nil || len(prog.ScopeResult.Packages) == 0 {
		return nil
	}
	out := map[string]bool{"main": true} // profiles name every main package "main"
	for _, p := range prog.ScopeResult.Packages {
		out[p] = true
	}
	return out
}

// unmatchedCauseOf refines kind for the leaf frame that allocated.
func unmatchedCauseOf(sample *profile.Sample, kind string, analysed map[string]bool) string {
	if kind != UnmatchedOther {
		return kind
	}
	for _, loc := range sample.Location {
		for _, line := range loc.Line {
			if line.Function == nil {
				continue
			}
			switch name := line.Function.Name; {
			case strings.HasPrefix(name, "reflect."):
				return causeReflection
			case analysed != nil && !analysed[attribution.PackageOf(name)]:
				return causeOutOfScope
			}
			return kind
		}
	}
	return kind
}

// unmatchedCause maps a kind of unmatched profile cost to a blocker.
var unmatchedCause = map[string][2]string{
	causeReflection:            {"reflection_created_storage", GroupDynamic},
	causeOutOfScope:            {"outside_analysis_scope", GroupDependency},
	UnmatchedRuntime:           {"runtime_internal_allocation", GroupImplementation},
	UnmatchedCompilerGenerated: {"no_static_site", GroupImplementation},
	UnmatchedOther:             {"no_static_site", GroupImplementation},
}

// runtimeAssistable are blockers whose ownership follows a dynamic hand-off
// that runtime bookkeeping (reference counting, goroutine-local ownership)
// could track. A site is only a runtime-bookkeeping opportunity when every
// blocker is one of these and the object holds no pointers, so it cannot be
// part of a cycle, which reference counting alone does not reclaim.
var runtimeAssistable = map[string]bool{
	"channel_ownership_unknown": true,
	"unjoined_goroutine":        true,
	"shared_mutable_state":      true,
}

// Blocker is one reason a lifetime is not established.
type Blocker struct {
	Code   string `json:"code"`
	Group  string `json:"group"`
	Source string `json:"source"` // the analyser's own code
}

// ReclamationSite is the per-allocation assessment. A static site (one
// allocation in the source) is distinct from its dynamic instances, which
// only a profile counts (Objects).
type ReclamationSite struct {
	AllocationID string `json:"allocation_id"`
	Function     string `json:"function"`
	Position     string `json:"position,omitempty"`
	Heap         bool   `json:"heap"`
	Ownership    string `json:"ownership,omitempty"`
	Lifetime     string `json:"lifetime,omitempty"`
	Primary      string `json:"primary"`
	// Opportunities are every class the site could reach (they overlap);
	// Primary is the one counted in totals.
	Opportunities []string `json:"opportunities,omitempty"`
	// Obligations are the lifetime obligations still outstanding.
	Obligations []string  `json:"outstanding_obligations,omitempty"`
	Assumptions []string  `json:"assumptions,omitempty"`
	Blockers    []Blocker `json:"blockers,omitempty"`
	// PrimaryBlocker is the first blocker, used for cost-weighted totals.
	PrimaryBlocker string `json:"primary_blocker,omitempty"`
	Evidence       string `json:"evidence"`
	// CandidateReleases counts proposed release points. They are
	// candidates only: AuthorisesReclamation is always false.
	CandidateReleases     int  `json:"candidate_releases"`
	AuthorisesReclamation bool `json:"authorises_reclamation"`
	// RetirementBoundary names where the lifetime is inferred to end:
	// release_point, iteration_end, region_end, or empty when unresolved.
	RetirementBoundary string `json:"retirement_boundary,omitempty"`
	PointerFree        *bool  `json:"pointer_free,omitempty"`
	GCClass            string `json:"gc_class"`
	Objects            int64  `json:"objects"`
	Bytes              int64  `json:"bytes"`
}

// ClassWeight is one row of a weighted breakdown.
type ClassWeight struct {
	Class  string  `json:"class"`
	Group  string  `json:"group,omitempty"`
	Weight Weight  `json:"weight"`
	Share  float64 `json:"share"`
}

// Strategy is one hypothetical memory-management strategy evaluated on the
// measured classes. Nothing here is implemented or proven.
type Strategy struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Classes     []string `json:"classes"`
	Assumptions []string `json:"assumptions"`
	Weight      Weight   `json:"weight"`
	Share       float64  `json:"share"`
	// Applicable is only set for strategy E (strict GC-free): whether the
	// whole program qualifies. Unestablished says what a verdict lacked.
	Applicable    *bool    `json:"applicable,omitempty"`
	Unestablished []string `json:"unestablished,omitempty"`
}

// Reclamation is the feasibility report.
type Reclamation struct {
	Note       string `json:"note"`
	WeightedBy string `json:"weighted_by"` // bytes or sites
	// Baseline is every heap allocation: analysed heap sites, implicit heap
	// operations and unmatched or ambiguous profile cost.
	Baseline Weight `json:"baseline"`
	// UnverifiedImplicitSites counts implicit operations that may allocate:
	// no compiler verdict and no profiled bytes. They are in no row, so a
	// report with any of them is not a complete account of the program.
	UnverifiedImplicitSites int           `json:"unverified_implicit_sites"`
	OutsideHeap             Weight        `json:"outside_heap_baseline"`
	Primary                 []ClassWeight `json:"primary"`
	Opportunities           []ClassWeight `json:"opportunities"`
	Evidence                []ClassWeight `json:"evidence"`
	Blockers                []ClassWeight `json:"primary_blockers"`
	BlockerGroups           []ClassWeight `json:"blocker_groups"`
	ContributingCodes       []ClassWeight `json:"contributing_blockers"`
	Obligations             []ClassWeight `json:"outstanding_obligations"`
	GCClasses               []ClassWeight `json:"gc_classes"`
	Strategies              []Strategy    `json:"strategies"`
	// IndependentlyEvaluated is the share of baseline whose lifetime was
	// checked by the independent model checker; it is reported apart from
	// the analyser's own conclusions.
	IndependentlyEvaluated Weight `json:"independently_evaluated"`
	// Candidate retirement by evidence: a boundary inferred without, and
	// only under, an external contract. Never added together silently.
	CandidateRetirement            Weight `json:"candidate_retirement_unconditional"`
	CandidateRetirementConditional Weight `json:"candidate_retirement_conditional"`
	// Unattributed splits the unmatched row by cause.
	Unattributed []ClassWeight     `json:"unattributed"`
	Sites        []ReclamationSite `json:"sites"`
}

func (w *Weight) addCost(sites int, objects, bytes int64) {
	w.Sites += sites
	w.Objects += objects
	w.Bytes += bytes
}

// pointerFree reports whether the allocated storage holds no pointers;
// nil when the type is unknown.
func pointerFree(site *flow.AllocSite) *bool {
	if site == nil || site.Value == nil {
		return nil
	}
	t := site.Value.Type()
	var elem types.Type
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		elem = u.Elem()
	case *types.Slice:
		elem = u.Elem()
	case *types.Map, *types.Chan:
		f := false // runtime structures with internal pointers
		return &f
	default:
		return nil
	}
	v := !hasPointers(elem, map[types.Type]bool{})
	return &v
}

func hasPointers(t types.Type, seen map[types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Kind() == types.String || u.Kind() == types.UnsafePointer || u.Kind() == types.UntypedNil
	case *types.Array:
		return hasPointers(u.Elem(), seen)
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if hasPointers(u.Field(i).Type(), seen) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func blockersOf(s lifetime.SiteReport) []Blocker {
	var out []Blocker
	seen := map[string]bool{}
	add := func(src string) {
		if src == "" || seen[src] {
			return
		}
		seen[src] = true
		m, ok := blockerMap[src]
		if !ok {
			m = [2]string{"model_unsupported", GroupImplementation}
			switch {
			case strings.Contains(src, "spawn") || strings.Contains(src, "join") || strings.Contains(src, "wait"):
				m = [2]string{"unjoined_goroutine", GroupPrecision}
			case strings.Contains(src, "alias"):
				m = [2]string{"unresolved_pointer_alias", GroupPrecision}
			case strings.Contains(src, "reflect"):
				m = [2]string{"reflection_created_storage", GroupDynamic}
			case strings.Contains(src, "unsafe"):
				m = [2]string{"unsafe_boundary", GroupSemantic}
			case strings.Contains(src, "cgo") || strings.Contains(src, "foreign"):
				m = [2]string{"foreign_call", GroupDependency}
			}
		}
		out = append(out, Blocker{Code: m[0], Group: m[1], Source: src})
	}
	// Root causes only. The analyser's blocker codes come first, then the
	// iteration analysis's own reasons (more specific code first, category
	// as fallback). reclaim.Plan.Declines are not consulted: without an
	// iteration analysis they repeat the analyser's codes under coarser
	// categories, and counting that echo as a second blocker would make
	// every unresolved site look aliased. A failed check condition is a
	// consequence and stands in only when no root cause is reported.
	for _, r := range s.Reasons {
		if !checkConditions[r.Code] {
			add(r.Code)
		}
	}
	if s.Iteration != nil {
		for _, r := range s.Iteration.Reasons {
			if _, ok := blockerMap[r.Code]; ok {
				add(r.Code)
			} else {
				add(r.Category)
			}
		}
	}
	if len(out) == 0 {
		for _, r := range s.Reasons {
			if strings.HasPrefix(r.Detail, waitGroupJoinFailed) {
				add("waitgroup_join_proof_failed")
			}
		}
	}
	if len(out) == 0 {
		for _, r := range s.Reasons {
			if checkConditions[r.Code] && r.Code != "no_blockers" {
				add(r.Code)
			}
		}
	}
	return out
}

// waitGroupJoinFailed starts the detail of a terminal_release_point
// condition that failed because a spawned borrower's join was not proven.
const waitGroupJoinFailed = "waitgroup join proof failed"

// checkConditions are the analyser's candidate conditions; a failed one is
// reported as a reason alongside the blocker that caused it.
var checkConditions = map[string]bool{
	"no_blockers": true, "not_in_loop": true, "supported_site_kind": true, "single_result_transfer": true,
	"terminal_release_point": true, "spawn_not_in_loop": true, "unique_spawn_transfer": true,
	"no_parent_alias_after_spawn": true, "no_deferred_or_panic_use": true, "channel_transfer_proof": true,
}

func classifyReclamation(s lifetime.SiteReport, p *reclaim.Plan, a SiteAttribution, alloc *flow.AllocSite) ReclamationSite {
	r := ReclamationSite{AllocationID: s.ID, Function: s.Function, Position: s.Position, Heap: a.Heap,
		Objects: a.Objects, Bytes: a.Bytes, PointerFree: pointerFree(alloc)}
	if p != nil {
		r.Ownership, r.Lifetime = string(p.Ownership), string(p.Lifetime.Scope)
		for _, o := range p.Obligations {
			if o.Status != "satisfied" && o.Status != "discharged" {
				r.Obligations = append(r.Obligations, o.Code)
			}
		}
		for _, as := range p.Assumptions {
			r.Assumptions = append(r.Assumptions, as.Code)
		}
	}
	for _, pc := range s.Assurance.Pending {
		r.Obligations = append(r.Obligations, pc)
	}
	r.CandidateReleases = len(s.Releases)
	if r.CandidateReleases == 0 && s.Release != nil {
		r.CandidateReleases = 1
	}
	r.Blockers = blockersOf(s)
	if len(r.Blockers) > 0 {
		r.PrimaryBlocker = r.Blockers[0].Code
	}
	conditional := a.TransformedConditional || s.Assurance.Basis == lifetime.BasisConditional || (p != nil && p.Verification.Static == reclaim.StaticConditional)
	switch {
	case s.Decision == lifetime.DecisionUnknown && a.Category != CategoryTransformed:
		r.Evidence = EvidenceNone
	case conditional:
		r.Evidence = EvidenceConditional
	case s.Assurance.IndependentlyChecked:
		r.Evidence = EvidenceModelChecked
	case s.Assurance.Basis == lifetime.BasisIncomplete:
		r.Evidence = EvidenceIncomplete
	default:
		r.Evidence = EvidenceStatic
	}

	opp := map[string]bool{}
	// The check conditions hold vacuously when nothing is spawned, so the
	// release points decide: a WaitGroup join is a bounded borrow, and a
	// release in another function than the allocating one is ownership
	// that moved there.
	waitJoin, transferred := false, false
	for _, rel := range append(append([]lifetime.ReleaseReport{}, s.Releases...), derefRelease(s.Release)...) {
		if rel.Kind == "wait_join" {
			waitJoin = true
		}
		if rel.Function != "" && rel.Function != s.Function {
			transferred = true
		}
	}
	reuse := p != nil && (p.Strategy == reclaim.BufferReuse || p.Strategy == reclaim.TypedReuse)
	reuseUnconditional := p != nil && (p.Eligible(false) || p.EligibleTyped(false))
	region := s.Decision == lifetime.DecisionRegionCandidate || (p != nil && (p.Strategy == reclaim.RegionReuse || p.Ownership == reclaim.OwnedByRegion))
	stack := p != nil && p.Strategy == reclaim.StackAllocation || s.Strategy == lifetime.StrategyStackOrEliminated
	candidate := s.Decision == lifetime.DecisionCandidate || s.Decision == lifetime.DecisionIterationCandidate
	switch {
	case s.Decision == lifetime.DecisionCandidate:
		r.RetirementBoundary = "release_point"
	case s.Decision == lifetime.DecisionIterationCandidate, reuse:
		r.RetirementBoundary = "iteration_end"
	case region:
		r.RetirementBoundary = "region_end"
	}
	if stack {
		opp[ReclaimStackEligible] = true
	}
	if reuse {
		opp[ReclaimReusableStorage] = true
	}
	if region {
		opp[ReclaimRegion] = true
	}
	if candidate {
		switch {
		case waitJoin:
			opp[ReclaimBoundedBorrow] = true
		case transferred:
			opp[ReclaimTransferred] = true
		default:
			opp[ReclaimUniqueOwner] = true
		}
	}
	if conditional {
		opp[ReclaimConditional] = true
	}
	assistable := s.Decision == lifetime.DecisionUnknown && len(r.Blockers) > 0
	for _, b := range r.Blockers {
		assistable = assistable && runtimeAssistable[b.Code]
	}
	if assistable {
		opp[ReclaimRuntimeBookkeeping] = true
	}

	switch {
	case !conditional && (a.Category == CategoryTransformed || reuseUnconditional):
		r.Primary = ReclaimReusableStorage
	case stack && !conditional:
		r.Primary = ReclaimStackEligible
	case conditional && (candidate || region || reuse || a.Category == CategoryTransformed):
		r.Primary = ReclaimConditional
	case region:
		r.Primary = ReclaimRegion
	case candidate && waitJoin:
		r.Primary = ReclaimBoundedBorrow
	case candidate && transferred:
		r.Primary = ReclaimTransferred
	case candidate:
		r.Primary = ReclaimUniqueOwner
	case assistable && r.PointerFree != nil && *r.PointerFree:
		r.Primary = ReclaimRuntimeBookkeeping
	default:
		r.Primary = ReclaimUnresolved
	}
	for _, c := range reclaimOrder {
		if opp[c] {
			r.Opportunities = append(r.Opportunities, c)
		}
	}

	short := candidate || region || reuse || stack || r.Lifetime == string(reclaim.ScopeIteration) || r.Lifetime == string(reclaim.ScopeFunction)
	switch {
	case r.PointerFree == nil:
		r.GCClass = "unknown_type"
	case short && *r.PointerFree:
		r.GCClass = "short_lived_pointer_free"
	case short:
		r.GCClass = "short_lived_pointer_containing"
	case *r.PointerFree:
		r.GCClass = "long_or_unknown_lived_pointer_free"
	default:
		r.GCClass = "long_or_unknown_lived_pointer_containing"
	}
	return r
}

func derefRelease(r *lifetime.ReleaseReport) []lifetime.ReleaseReport {
	if r == nil {
		return nil
	}
	return []lifetime.ReleaseReport{*r}
}

// buildReclamation classifies every analysed site and completes the
// denominator with implicit and unmatched profile cost.
func buildReclamation(rep *Report, analysis *lifetime.Report, plans map[string]*reclaim.Plan, attrs []SiteAttribution, allocByID map[string]*flow.AllocSite, wholeProgram bool) *Reclamation {
	rc := &Reclamation{
		Note: "analysis only: lifetime classes and hypothetical strategies; nothing here is implemented, proven or authorises reclamation",
	}
	byBytes := rep.Profile != nil && rep.Profile.AllocBytes > 0
	rc.WeightedBy = "sites"
	if byBytes {
		rc.WeightedBy = "bytes"
	}
	primary := map[string]*Weight{}
	opps := map[string]*Weight{}
	evidence := map[string]*Weight{}
	blockers := map[string]*Weight{}
	blockerGroup := map[string]string{}
	groups := map[string]*Weight{}
	contributing := map[string]*Weight{}
	obligations := map[string]*Weight{}
	gc := map[string]*Weight{}
	unattributed := map[string]*Weight{}
	bump := func(m map[string]*Weight, k string, sites int, o, b int64) {
		w := m[k]
		if w == nil {
			w = &Weight{}
			m[k] = w
		}
		w.addCost(sites, o, b)
	}
	for i, s := range analysis.Sites {
		a := attrs[i]
		r := classifyReclamation(s, plans[s.ID], a, allocByID[s.ID])
		// A site the compiler keeps off the heap is outside the baseline only
		// when no profiled byte landed on it: a non-escaping make with a
		// variable length is still heap allocated above a small size, and
		// those bytes are heap work.
		if (!a.Heap || a.Category == CategoryStack) && a.Objects == 0 && a.Bytes == 0 {
			r.Primary = ReclaimAlreadyEliminated
			r.Evidence = EvidenceNotApplicable
			rc.OutsideHeap.addCost(1, a.Objects, a.Bytes)
			rc.Sites = append(rc.Sites, r)
			continue
		}
		rc.Baseline.addCost(1, a.Objects, a.Bytes)
		bump(primary, r.Primary, 1, a.Objects, a.Bytes)
		for _, o := range r.Opportunities {
			bump(opps, o, 1, a.Objects, a.Bytes)
		}
		bump(evidence, r.Evidence, 1, a.Objects, a.Bytes)
		switch {
		case r.RetirementBoundary == "":
		case r.Evidence == EvidenceConditional:
			rc.CandidateRetirementConditional.addCost(1, a.Objects, a.Bytes)
		default:
			rc.CandidateRetirement.addCost(1, a.Objects, a.Bytes)
		}
		if r.Evidence == EvidenceModelChecked {
			rc.IndependentlyEvaluated.addCost(1, a.Objects, a.Bytes)
		}
		if r.Primary == ReclaimUnresolved || r.Primary == ReclaimRuntimeBookkeeping {
			if len(r.Blockers) == 0 {
				r.Blockers = []Blocker{{Code: "no_reason_reported", Group: GroupImplementation}}
				r.PrimaryBlocker = "no_reason_reported"
			}
			bump(blockers, r.PrimaryBlocker, 1, a.Objects, a.Bytes)
			blockerGroup[r.PrimaryBlocker] = r.Blockers[0].Group
			bump(groups, r.Blockers[0].Group, 1, a.Objects, a.Bytes)
			seen := map[string]bool{}
			for _, b := range r.Blockers {
				if !seen[b.Code] {
					seen[b.Code] = true
					bump(contributing, b.Code, 1, a.Objects, a.Bytes)
				}
			}
		}
		for _, o := range r.Obligations {
			bump(obligations, o, 1, a.Objects, a.Bytes)
		}
		bump(gc, r.GCClass, 1, a.Objects, a.Bytes)
		rc.Sites = append(rc.Sites, r)
	}
	// Implicit heap operations (closures, boxing, append growth, ...) have no
	// analysed site, so no lifetime: they count as their own class.
	if rep.Implicit != nil {
		for _, s := range rep.Implicit.Sites {
			if s.Escape != ImplicitHeap && s.Bytes == 0 {
				if s.Escape == ImplicitUnverified {
					rc.UnverifiedImplicitSites++
				}
				continue
			}
			rc.Baseline.addCost(1, s.Objects, s.Bytes)
			bump(primary, ReclaimImplicit, 1, s.Objects, s.Bytes)
			bump(evidence, EvidenceNone, 1, s.Objects, s.Bytes)
			bump(blockers, "model_unsupported", 1, s.Objects, s.Bytes)
			blockerGroup["model_unsupported"] = GroupImplementation
			bump(groups, GroupImplementation, 1, s.Objects, s.Bytes)
			bump(gc, "unknown_type", 1, s.Objects, s.Bytes)
		}
	}
	// Unmatched and ambiguous profile cost stays in the denominator.
	if byBytes {
		uo, ub := rep.UnmatchedObjects+rep.AmbiguousObjects, rep.UnmatchedBytes+rep.AmbiguousBytes
		rc.Baseline.addCost(0, uo, ub)
		bump(primary, ReclaimUnmatched, 0, uo, ub)
		bump(evidence, EvidenceNone, 0, uo, ub)
		// Each unattributed byte still has one cause, so the primary blocker
		// rows cover everything without an established lifetime.
		cause := func(code, group string, o, b int64) {
			if o == 0 && b == 0 {
				return
			}
			bump(unattributed, code, 0, o, b)
			bump(blockers, code, 0, o, b)
			blockerGroup[code] = group
			bump(groups, group, 0, o, b)
		}
		cause("ambiguous_allocation_identity", GroupImplementation, rep.AmbiguousObjects, rep.AmbiguousBytes)
		for kind, c := range rep.unmatchedCauses {
			m, ok := unmatchedCause[kind]
			if !ok {
				m = [2]string{"no_static_site", GroupImplementation}
			}
			cause(m[0], m[1], c.Objects, c.Bytes)
		}
		if rt := rep.UnmatchedByKind["runtime"]; rt.Bytes > 0 {
			bump(gc, "runtime_managed", 0, rt.Objects, rt.Bytes)
			bump(gc, "unknown_type", 0, uo-rt.Objects, ub-rt.Bytes)
		} else {
			bump(gc, "unknown_type", 0, uo, ub)
		}
	}
	share := func(w Weight) float64 {
		if byBytes {
			if rc.Baseline.Bytes == 0 {
				return 0
			}
			return float64(w.Bytes) / float64(rc.Baseline.Bytes)
		}
		if rc.Baseline.Sites == 0 {
			return 0
		}
		return float64(w.Sites) / float64(rc.Baseline.Sites)
	}
	rows := func(m map[string]*Weight, order []string, group map[string]string) []ClassWeight {
		var out []ClassWeight
		keys := order
		if keys == nil {
			for k := range m {
				keys = append(keys, k)
			}
			sort.Slice(keys, func(i, j int) bool {
				a, b := m[keys[i]], m[keys[j]]
				if a.Bytes != b.Bytes {
					return a.Bytes > b.Bytes
				}
				if a.Sites != b.Sites {
					return a.Sites > b.Sites
				}
				return keys[i] < keys[j]
			})
		}
		for _, k := range keys {
			w := Weight{}
			if m[k] != nil {
				w = *m[k]
			}
			out = append(out, ClassWeight{Class: k, Group: group[k], Weight: w, Share: share(w)})
		}
		return out
	}
	rc.Primary = rows(primary, reclaimOrder, nil)
	rc.Opportunities = rows(opps, nil, nil)
	rc.Evidence = rows(evidence, nil, nil)
	rc.Blockers = rows(blockers, nil, blockerGroup)
	rc.BlockerGroups = rows(groups, nil, nil)
	rc.ContributingCodes = rows(contributing, nil, nil)
	rc.Obligations = rows(obligations, nil, nil)
	rc.GCClasses = rows(gc, nil, nil)
	rc.Unattributed = rows(unattributed, nil, blockerGroup)

	sum := func(classes ...string) Weight {
		var w Weight
		for _, c := range classes {
			if primary[c] != nil {
				w.addCost(primary[c].Sites, primary[c].Objects, primary[c].Bytes)
			}
		}
		return w
	}
	static := []string{ReclaimStackEligible, ReclaimReusableStorage, ReclaimUniqueOwner, ReclaimTransferred, ReclaimBoundedBorrow}
	withRegions := append(append([]string{}, static...), ReclaimRegion)
	withRuntime := append(append([]string{}, withRegions...), ReclaimRuntimeBookkeeping)
	strat := func(id, name string, classes, assumptions []string) Strategy {
		w := sum(classes...)
		return Strategy{ID: id, Name: name, Classes: classes, Assumptions: assumptions, Weight: w, Share: share(w)}
	}
	rc.Strategies = []Strategy{
		strat("A", "static lifetime inference only", static, []string{
			"no dynamic bookkeeping", "unconditional static conclusions only (conditional lifetimes excluded)",
			"candidate release points would still need independent verification before any reclamation"}),
		strat("B", "static inference plus inferred regions", withRegions, []string{
			"as A", "a region's members share one reclamation boundary; region bounded retention is not proven by the analyser"}),
		strat("C", "static inference plus runtime-assisted ownership", withRuntime, []string{
			"as B", "runtime bookkeeping (reference counting or goroutine-local ownership) for pointer-free objects handed between goroutines or stored in shared state",
			"pointer-containing shared objects are excluded: they may form cycles, which reference counting alone does not reclaim"}),
		strat("C+", "C plus accepted contract assumptions", append(append([]string{}, withRuntime...), ReclaimConditional), []string{
			"as C", "every listed external contract (io, decoder) is accepted as true"}),
	}
	d := strat("D", "hybrid compiler and tracing collector", withRuntime, []string{
		"as C for the covered weight", "the existing collector stays responsible for everything else"})
	d.Name = "hybrid compiler and tracing collector (weight covered by the compiler side; the collector keeps the rest)"
	rc.Strategies = append(rc.Strategies, d)
	rest := sum(ReclaimUnresolved, ReclaimImplicit, ReclaimUnmatched, ReclaimConditional)
	// "Qualifies" is a claim about the whole program, so it needs a complete
	// account of it: every dependency analysed, a profile, and a compiler
	// verdict for every implicit operation.
	var gaps []string
	if !wholeProgram {
		gaps = append(gaps, "dependencies are outside the analysis scope (use -scope=all)")
	}
	if !byBytes {
		gaps = append(gaps, "no allocation profile")
	}
	if rc.UnverifiedImplicitSites > 0 {
		gaps = append(gaps, "implicit operations without a compiler verdict (use -escape=auto)")
	}
	ok := len(gaps) == 0 && rest.Sites == 0 && rest.Bytes == 0
	e := strat("E", "strict GC-free compilation", withRuntime, []string{
		"the program qualifies only if no allocation is unresolved, implicit, unmatched or conditional"})
	e.Applicable, e.Unestablished = &ok, gaps
	rc.Strategies = append(rc.Strategies, e)
	return rc
}
