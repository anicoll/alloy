package coverage

import (
	"fmt"
	"go/types"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/google/pprof/profile"
	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/attribution"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/loopown"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/summary"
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
	// ReclaimStackEligible is a guess, not a verdict: SSA shows a local
	// whose address stays in the function, and the compiler was not asked
	// or did not say. It stays in the baseline, in no lifetime total.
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
	// Outside the heap baseline, and not the same thing: an eliminated
	// allocation has no storage at all, a stack-placed one has storage the
	// compiler reports it keeps off the heap.
	ReclaimEliminated    = "allocation_eliminated"
	ReclaimCompilerStack = "compiler_stack_placed"
)

var reclaimOrder = []string{
	ReclaimStackEligible, ReclaimReusableStorage, ReclaimUniqueOwner, ReclaimTransferred,
	ReclaimBoundedBorrow, ReclaimRegion, ReclaimConditional, ReclaimRuntimeBookkeeping,
	ReclaimUnresolved, ReclaimImplicit, ReclaimUnmatched,
}

// Evidence classes, from strongest to none. Conditional evidence is never
// merged with unconditional evidence.
const (
	EvidenceModelChecked = "independently_model_checked"
	EvidenceStatic       = "static_unconditional"
	EvidenceConditional  = "static_conditional"
	// EvidenceIncomplete: a shape was recognised but its bound is not
	// established. A region's bounded lifetime and the termination of its
	// traversal are among its own outstanding obligations.
	EvidenceIncomplete = "static_incomplete"
	// EvidenceSSAGuess: placement read off SSA without a compiler verdict.
	EvidenceSSAGuess      = "ssa_placement_guess"
	EvidenceNone          = "none"
	EvidenceNotApplicable = "not_applicable"
)

// Obligations the report adds to the analyser's own.
const (
	// ObligationBorrowerCompletion: the release point is inside a spawned
	// function and nothing joins it. A goroutine that blocks before its
	// last use never reaches the point.
	ObligationBorrowerCompletion = "borrower_completion"
	// ObligationNoRetention: a callee is believed, not shown, to keep nothing.
	ObligationNoRetention = "no_retention_by_callee"
	// ObligationSharedOwnership: the shared ownership decision (issue #171)
	// declines a lifetime that the iteration analysis had accepted. The
	// blockers say what it left open.
	ObligationSharedOwnership = "shared_ownership_decision"
	// ObligationStackPlacement: only the compiler can settle an SSA guess.
	ObligationStackPlacement = "compiler_stack_placement"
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
	storeIntoLocal:               {"unresolved_pointer_alias", GroupPrecision},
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
	// a failed condition, but recorded only when nothing else is wrong (#171)
	"release_not_unique_on_path": {"no_release_point_found", GroupPrecision},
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

// storeIntoLocal is the part of store_escape that names no sharing: the object
// is stored into a local variable that the trace does not follow. Whether
// others can read that variable is not known.
const storeIntoLocal = "store_escape_into_local"

// storesIntoLocals answers whether a store_escape of one allocation is a store
// into a variable. Package flow words that the same as a store into the
// argument array of append or into another allocated object, which do pass the
// object on.
type storesIntoLocals struct {
	at  map[string]bool // by position
	all bool            // of every such store, for one whose position differs
}

const intoLocal = "stored into an address-taken local"

func localStores(g *flow.Graph, alloc *flow.AllocSite) storesIntoLocals {
	out := storesIntoLocals{at: map[string]bool{}}
	if g == nil || alloc == nil {
		return out
	}
	out.all = true
	for _, b := range g.TraceFrom(alloc, map[ssa.Value][]string{alloc.Value: nil}, flow.DeepMode).Blockers {
		st, ok := b.Instr.(*ssa.Store)
		if !ok || !strings.Contains(b.Detail, intoLocal) {
			continue
		}
		a, ok := flow.RootOfAddr(st.Addr).(*ssa.Alloc)
		ok = ok && !slices.Contains([]string{"varargs", "complit", "slicelit", "makeslice", "new"}, a.Comment)
		out.all = out.all && ok
		if pos := g.Position(st); pos != "" {
			before, seen := out.at[pos]
			out.at[pos] = ok && (before || !seen)
		}
	}
	return out
}

// refined splits store_escape by what the object was stored in.
func (l storesIntoLocals) refined(code, detail, position string) string {
	if code != "store_escape" || !strings.Contains(detail, intoLocal) {
		return code
	}
	if local, ok := l.at[position]; ok && !local || !ok && !l.all {
		return code
	}
	return storeIntoLocal
}

// sharedBlockerMap does the same for the names that only the shared ownership
// decision uses (packages ownership and loopown, issue #171). Its other
// blockers carry the analyser's own codes and use blockerMap.
var sharedBlockerMap = map[string][2]string{
	// the storage is handed on, or a reference to it is kept
	ownership.Captured:        {"unresolved_pointer_alias", GroupPrecision},
	ownership.Spawned:         {"unjoined_goroutine", GroupPrecision},
	ownership.StoredInside:    {"unresolved_pointer_alias", GroupPrecision},
	ownership.HeldInAggregate: {"unresolved_pointer_alias", GroupPrecision},
	// a callee's summary, which does not say what the callee does
	ownership.CalleeRetains: {"unknown_call_effect", GroupDependency},
	ownership.CalleeSpawns:  {"unjoined_goroutine", GroupPrecision},
	ownership.CalleeUnknown: {"unknown_call_effect", GroupDependency},
	// code that can run and was not analysed
	ownership.SummaryNotConverged:    {"analysis_limit", GroupPrecision},
	ownership.CallersNotAnalysed:     {"outside_analysis_scope", GroupDependency},
	ownership.AccessorNotAnalysed:    {"outside_analysis_scope", GroupDependency},
	loopown.TestsNotAnalysed:         {"outside_analysis_scope", GroupDependency},
	loopown.InstantiationNotAnalysed: {"unknown_interface_target", GroupPrecision},
	ownership.MethodsNotEnumerated:   {"unknown_interface_target", GroupPrecision},
	// a contract that was assumed and that nothing checks
	ownership.ExternalContract: {"unverified_contract", GroupAssumption},
	// which allocation, or which operation, the decision would be about
	ownership.AmbiguousIdentity: {"ambiguous_allocation_identity", GroupImplementation},
	ownership.NoDecision:        {"incomplete_frontend", GroupImplementation},
	ownership.UnknownStrategy:   {"model_unsupported", GroupImplementation},
	ownership.OperationUnknown:  {"model_unsupported", GroupImplementation},
	ownership.OperationMismatch: {"model_unsupported", GroupImplementation},
	// Slot containers, slice fields, and obligations a strategy forgot. No
	// plan asks about them, so no site has these today.
	ownership.HolderElsewhere:     {"model_unsupported", GroupImplementation},
	ownership.ObligationNotPassed: {"model_unsupported", GroupImplementation},
	ownership.RecordNotReused:     {"model_unsupported", GroupImplementation},
	ownership.HolderNotTraced:     {"model_unsupported", GroupImplementation},
	ownership.HolderNotIdentified: {"unresolved_pointer_alias", GroupPrecision},
	ownership.HolderPublished:     {"shared_mutable_state", GroupSemantic},
	ownership.HolderCopied:        {"unresolved_pointer_alias", GroupPrecision},
	ownership.HolderConverted:     {"unresolved_pointer_alias", GroupPrecision},
	ownership.HolderReflect:       {"unsafe_boundary", GroupSemantic},
	ownership.FieldNotOnlyRead:    {"unresolved_pointer_alias", GroupPrecision},
}

// assumptionNotAccepted starts the name of a blocker for a trusted assumption
// that the shared decision was not told to accept.
const assumptionNotAccepted = "assumption_not_accepted:"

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
	// Placement says where the storage lives and who says so (Placement*).
	Placement string `json:"placement"`
	// Opportunities are every class the site could reach (they overlap);
	// Primary is the one counted in totals.
	Opportunities []string `json:"opportunities,omitempty"`
	// Obligations are the lifetime obligations still outstanding. For a site
	// without a lifetime they are the conditions the analysis found failed.
	Obligations []string `json:"outstanding_obligations,omitempty"`
	// Assumptions name each contract or library summary the lifetime rests
	// on, as "kind: function ...".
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
	// AmbiguousIdentity: profiled bytes landed on this site's line that
	// another allocation there may have made. They are not in Bytes; see
	// AmbiguousLine.
	AmbiguousIdentity bool  `json:"ambiguous_identity,omitempty"`
	Objects           int64 `json:"objects"`
	Bytes             int64 `json:"bytes"`
}

// AmbiguousLine is profile cost on a line with several allocations. Which
// one made it stays unknown. Class is set only when every candidate left
// would put the bytes in that same class.
type AmbiguousLine struct {
	Candidates []string `json:"candidates"`
	// KeptOffHeap are candidates dropped because the compiler, in a message
	// about that very operation, keeps them off the heap.
	KeptOffHeap []string `json:"kept_off_heap,omitempty"`
	// Unaccounted is what else on the line may have made the bytes. While
	// there is anything, they go to no candidate, even a single one.
	Unaccounted    []string  `json:"unaccounted,omitempty"`
	Class          string    `json:"class,omitempty"`
	Evidence       string    `json:"evidence,omitempty"`
	PrimaryBlocker string    `json:"primary_blocker,omitempty"`
	Blockers       []Blocker `json:"blockers,omitempty"`
	Objects        int64     `json:"objects"`
	Bytes          int64     `json:"bytes"`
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
	OutsideHeapClasses      []ClassWeight `json:"outside_heap_classes"`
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
	// CandidateRetirementIncomplete is a proposed boundary whose bound is
	// not established (regions). It is in neither total above.
	CandidateRetirementIncomplete Weight `json:"candidate_retirement_incomplete"`
	// AmbiguousClassKnown is cost whose class every candidate on the line
	// shares, while the site that made it stays unknown. It is part of that
	// class's row. AmbiguousResolved had one candidate left once the
	// compiler ruled out the others, and is counted at that site.
	AmbiguousClassKnown Weight `json:"ambiguous_class_known"`
	AmbiguousResolved   Weight `json:"ambiguous_resolved_by_compiler"`
	// LifetimeWithheld is cost beside a site with a lifetime, on a line that
	// is not accounted for in full. It is in the unmatched row.
	LifetimeWithheld Weight          `json:"lifetime_withheld"`
	AmbiguousLines   []AmbiguousLine `json:"ambiguous_lines,omitempty"`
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

// blockerOf maps a code of the analyser or of the shared decision.
func blockerOf(src string) Blocker {
	m, ok := blockerMap[src]
	if !ok {
		m, ok = sharedBlockerMap[src]
	}
	if !ok {
		m = [2]string{"model_unsupported", GroupImplementation}
		switch {
		case strings.HasPrefix(src, assumptionNotAccepted):
			m = [2]string{"unverified_contract", GroupAssumption}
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
	return Blocker{Code: m[0], Group: m[1], Source: src}
}

// sharedDeclines returns what the shared ownership decision (issue #171) left
// open about a plan that the iteration analysis had accepted, and whether it
// declined the plan. The plan does not name its author, but the shape does: an
// iteration candidate is satisfied or conditional when it is built, and only
// reclaim's authorise, or askShared here, turns it into a failed one. All
// declines of such a plan are the decision's.
func sharedDeclines(p *reclaim.Plan) (open []reclaim.Decline, declined bool) {
	if p == nil || p.AnalyserDecision != lifetime.DecisionIterationCandidate || p.Verification.Static != reclaim.StaticFailed {
		return nil, false
	}
	return p.Declines, true
}

// askShared puts an iteration candidate to the shared decision that reclaim did
// not ask about, because no rewriter supports its type. That says nothing about
// its lifetime, and the iteration analysis alone can miss a reference that is
// loaded back from the storage. p becomes what reclaim would have made of it.
func askShared(auth *loopown.Authority, s lifetime.SiteReport, p *reclaim.Plan, site *flow.AllocSite) {
	if p.AnalyserDecision != lifetime.DecisionIterationCandidate || p.Strategy != reclaim.RetainGC || p.Verification.Static == reclaim.StaticFailed {
		return
	}
	own := ownership.Obligation{Name: ownership.NotLoopCarried, Proof: "iteration_confinement"}
	for _, as := range p.Assumptions {
		own.Assumes = append(own.Assumes, as.Code)
	}
	ans := loopown.Answer{Open: []ownership.Blocker{{Name: ownership.NoDecision, Position: p.Allocation.Position}}}
	if site != nil {
		ans = auth.Allocation(site, ownership.Typed, "reset-typed-value", own)
	}
	var open []reclaim.Decline
	for _, b := range ans.Open {
		open = append(open, reclaim.Decline{Code: b.Name, Detail: loopown.Detail(b), Position: b.Position})
	}
	switch {
	case restsOnContract(open, externalPremises(s, p)):
		p.Verification.Static = reclaim.StaticConditional
	case len(open) > 0:
		p.Ownership, p.Verification.Static, p.Declines = reclaim.OwnedUnknown, reclaim.StaticFailed, open
	}
	for _, code := range ans.Assumes {
		if !slices.ContainsFunc(p.Assumptions, func(as iterlife.Assumption) bool { return as.Code == code }) {
			p.Assumptions = append(p.Assumptions, loopown.Assumption(code, p.Allocation.Position))
			p.Verification.Static = reclaim.StaticConditional
		}
	}
}

// aboutContract reports a decline that says only that an external contract is
// assumed: as a fact, or as an assumption of the plan that is not accepted.
func aboutContract(d reclaim.Decline) bool {
	return d.Code == ownership.ExternalContract || d.Code == assumptionNotAccepted+ownership.ExternalContract
}

// restsOnContract reports whether external contracts, all named in premises,
// are the only thing the shared decision left open. The lifetime then holds
// under those contracts, whether or not a rewriter may rely on them.
func restsOnContract(open []reclaim.Decline, premises []string) bool {
	return len(open) > 0 && !slices.ContainsFunc(open, func(d reclaim.Decline) bool { return !aboutContract(d) }) &&
		slices.ContainsFunc(premises, func(a string) bool { return strings.HasPrefix(a, ownership.ExternalContract+": ") })
}

// sharedBlockers are the root causes among the shared decision's declines, one
// per name, contracts last: with another cause open, accepting the contract
// would not help. What a callee's summary says about an argument repeats, in
// coarser words, what the trace found inside the callee, so it stands in only
// when the trace names no cause.
func sharedBlockers(open []reclaim.Decline, local storesIntoLocals) []Blocker {
	traced := slices.ContainsFunc(open, func(d reclaim.Decline) bool {
		_, ok := blockerMap[d.Code]
		return ok && d.Code != ownership.Returned
	})
	var out, contracts []Blocker
	for _, d := range open {
		b := blockerOf(local.refined(d.Code, d.Detail, d.Position))
		switch {
		case slices.Contains(out, b) || slices.Contains(contracts, b):
		case traced && (d.Code == ownership.CalleeRetains || d.Code == ownership.CalleeSpawns || d.Code == ownership.CalleeUnknown):
		case aboutContract(d):
			contracts = append(contracts, b)
		default:
			out = append(out, b)
		}
	}
	return append(out, contracts...)
}

func blockersOf(s lifetime.SiteReport, local storesIntoLocals) []Blocker {
	var out []Blocker
	seen := map[string]bool{}
	add := func(src string) {
		if src == "" || seen[src] {
			return
		}
		seen[src] = true
		out = append(out, blockerOf(src))
	}
	// Root causes only. The analyser's blocker codes come first, then the
	// iteration analysis's own reasons (more specific code first, category
	// as fallback). reclaim.Plan.Declines are not consulted here: they repeat
	// these reasons, without an iteration analysis under coarser categories,
	// and counting that echo as a second blocker would make every unresolved
	// site look aliased. The exception, a plan that only the shared ownership
	// decision declines, is for sharedBlockers. A failed check condition is a
	// consequence and stands in only when no root cause is reported.
	for _, r := range s.Reasons {
		if !checkConditions[r.Code] {
			add(local.refined(r.Code, r.Detail, r.Position))
		}
	}
	if s.Iteration != nil {
		for _, r := range s.Iteration.Reasons {
			if _, ok := blockerMap[r.Code]; ok {
				add(local.refined(r.Code, r.Detail, r.Position))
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

// appendNew appends the values not yet in list.
func appendNew(list []string, values ...string) []string {
	for _, v := range values {
		if !slices.Contains(list, v) {
			list = append(list, v)
		}
	}
	return list
}

// externalPremises names every contract and hand-written library summary the
// site's lifetime rests on. A summary is conditional like a contract: nobody
// checked the library's body. Effects inferred from source or fixed by the
// language are not premises.
func externalPremises(s lifetime.SiteReport, p *reclaim.Plan) []string {
	var out []string
	if p != nil {
		for _, as := range p.Assumptions {
			text := as.Code
			if as.Function != "" {
				text += ": " + as.Function
			}
			if as.Source != "" {
				text += " (" + as.Source + ")"
			}
			out = appendNew(out, text)
		}
		for _, c := range p.Calls {
			if c.Evidence == summary.EvidencePackageSummary {
				out = appendNew(out, string(c.Evidence)+": "+c.Callee+" ("+c.Note+")")
			}
		}
	}
	for _, use := range s.ConditionalOn {
		out = appendNew(out, "external_contract: "+use)
	}
	return out
}

// releasedBySpawn reports whether a release point of the site lies in a
// function the storage was handed to with a go statement.
func releasedBySpawn(g *flow.Graph, alloc *flow.AllocSite, releases []lifetime.ReleaseReport) bool {
	if g == nil || alloc == nil || len(releases) == 0 {
		return false
	}
	in := map[string]bool{}
	for _, r := range releases {
		if r.Kind != "wait_join" {
			in[r.Function] = true
		}
	}
	if len(in) == 0 {
		return false
	}
	tr := g.TraceFrom(alloc, map[ssa.Value][]string{alloc.Value: nil}, flow.DeepMode)
	for _, sp := range tr.Spawns {
		if sp.Callee != nil && in[sp.Callee.String()] {
			return true
		}
	}
	// A candidate's capturing closures are only ever spawned; any other
	// capture is a blocker.
	for _, c := range tr.Captures {
		if c.ClosureFunc != nil && in[c.ClosureFunc.String()] {
			return true
		}
	}
	return false
}

func classifyReclamation(s lifetime.SiteReport, p *reclaim.Plan, a SiteAttribution, alloc *flow.AllocSite, g *flow.Graph, placement string) ReclamationSite {
	r := ReclamationSite{AllocationID: s.ID, Function: s.Function, Position: s.Position, Heap: a.Heap,
		Placement: placement, Objects: a.Objects, Bytes: a.Bytes, PointerFree: pointerFree(alloc)}
	premises := externalPremises(s, p)
	open, declined := sharedDeclines(p)
	// Declined for nothing but a named contract: conditional, not unresolved.
	onContract := declined && restsOnContract(open, premises)
	declined = declined && !onContract
	// Rewrites are matched to sites by position, which instances of a generic
	// function share. The shared decision is about this very site.
	transformed := a.Category == CategoryTransformed && !declined
	// A region shape whose plan the analysis marked failed or unbounded (a
	// list that keeps growing in a loop) has no lifetime, whatever its shape.
	unresolved := declined || !transformed && !onContract && (s.Decision == lifetime.DecisionUnknown ||
		p != nil && (p.Verification.Static == reclaim.StaticFailed || p.Lifetime.Scope == reclaim.ScopeUnbounded))
	releases := append(append([]lifetime.ReleaseReport{}, s.Releases...), derefRelease(s.Release)...)
	if p != nil {
		r.Ownership, r.Lifetime = string(p.Ownership), string(p.Lifetime.Scope)
		for _, o := range p.Obligations {
			if o.Status != "satisfied" && o.Status != "discharged" {
				r.Obligations = appendNew(r.Obligations, o.Code)
			}
		}
	}
	switch {
	case declined:
		// The plan keeps the scope that the iteration analysis inferred.
		r.Lifetime = string(reclaim.ScopeUnknown)
	case onContract:
		r.Ownership = string(reclaim.OwnedByIteration)
	}
	r.Obligations = appendNew(r.Obligations, s.Assurance.Pending...)
	if declined {
		r.Obligations = appendNew(r.Obligations, ObligationSharedOwnership)
	} else if unresolved {
		for _, c := range s.Conditions {
			if !c.OK {
				r.Obligations = appendNew(r.Obligations, c.Code)
			}
		}
		if s.Iteration != nil {
			for _, o := range s.Iteration.Obligations {
				if o.Status != iterlife.Satisfied {
					r.Obligations = appendNew(r.Obligations, o.Code)
				}
			}
		}
	} else if r.Assumptions = premises; len(r.Assumptions) > 0 {
		r.Obligations = appendNew(r.Obligations, ObligationNoRetention)
	}
	if s.Decision == lifetime.DecisionCandidate && releasedBySpawn(g, alloc, releases) {
		r.Obligations = appendNew(r.Obligations, ObligationBorrowerCompletion)
	}
	r.CandidateReleases = len(s.Releases)
	if r.CandidateReleases == 0 && s.Release != nil {
		r.CandidateReleases = 1
	}
	var local storesIntoLocals
	if slices.ContainsFunc(s.Reasons, func(r lifetime.Reason) bool { return strings.Contains(r.Detail, intoLocal) }) ||
		slices.ContainsFunc(open, func(d reclaim.Decline) bool { return strings.Contains(d.Detail, intoLocal) }) {
		local = localStores(g, alloc)
	}
	if r.Blockers = blockersOf(s, local); declined {
		r.Blockers = sharedBlockers(open, local)
	}
	conditional := !unresolved && (a.TransformedConditional || len(r.Assumptions) > 0 ||
		s.Assurance.Basis == lifetime.BasisConditional || (p != nil && p.Verification.Static == reclaim.StaticConditional))
	region := !unresolved && (s.Decision == lifetime.DecisionRegionCandidate || (p != nil && (p.Strategy == reclaim.RegionReuse || p.Ownership == reclaim.OwnedByRegion)))
	switch {
	case unresolved:
		r.Evidence = EvidenceNone
	case region && !transformed:
		r.Evidence = EvidenceIncomplete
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
	for _, rel := range releases {
		if rel.Kind == "wait_join" {
			waitJoin = true
		}
		if rel.Function != "" && rel.Function != s.Function {
			transferred = true
		}
	}
	reuse := onContract || p != nil && (p.Strategy == reclaim.BufferReuse || p.Strategy == reclaim.TypedReuse)
	reuseUnconditional := p != nil && (p.Eligible(false) || p.EligibleTyped(false))
	stack := placement == PlacementSSAGuess
	candidate := !unresolved && (s.Decision == lifetime.DecisionCandidate || s.Decision == lifetime.DecisionIterationCandidate)
	switch {
	case declined:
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
	// The shared decision names what it could not rule out, not a hand-off
	// that bookkeeping could follow.
	assistable := unresolved && !declined && len(r.Blockers) > 0
	for _, b := range r.Blockers {
		assistable = assistable && runtimeAssistable[b.Code]
	}
	if assistable {
		opp[ReclaimRuntimeBookkeeping] = true
	}

	switch {
	case stack && !transformed:
		// A guess about placement is not a lifetime conclusion.
		r.Primary, r.Evidence, r.RetirementBoundary = ReclaimStackEligible, EvidenceSSAGuess, ""
		r.Obligations = []string{ObligationStackPlacement}
	case !conditional && (transformed || reuseUnconditional):
		r.Primary = ReclaimReusableStorage
	case region && !transformed:
		r.Primary = ReclaimRegion
	case conditional && (candidate || reuse || transformed):
		r.Primary = ReclaimConditional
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
	if withoutLifetime(r.Primary) && len(r.Blockers) == 0 {
		r.Blockers = []Blocker{{Code: "no_reason_reported", Group: GroupImplementation}}
	}
	if len(r.Blockers) > 0 {
		r.PrimaryBlocker = r.Blockers[0].Code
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

// claimsLifetime reports the classes that say when an allocation dies.
func claimsLifetime(class string) bool {
	switch class {
	case ReclaimReusableStorage, ReclaimUniqueOwner, ReclaimTransferred, ReclaimBoundedBorrow, ReclaimRegion, ReclaimConditional:
		return true
	}
	return false
}

// openInstances asks the shared ownership decision's instance index (#171)
// whether every instantiation of the generic function around a site was
// analysed. Whatever else that decision leaves open is not the question here.
func openInstances(auth *loopown.Authority) func(*flow.AllocSite) string {
	return func(site *flow.AllocSite) string {
		for _, b := range auth.Allocation(site, ownership.Typed, "reset-typed-value").Open {
			switch b.Name {
			case loopown.InstantiationNotAnalysed, loopown.TestsNotAnalysed, ownership.CallersNotAnalysed:
				return "a generic function that may run with other type arguments"
			}
		}
		return ""
	}
}

// withoutLifetime reports the site classes that owe a blocker.
func withoutLifetime(class string) bool {
	return class == ReclaimUnresolved || class == ReclaimRuntimeBookkeeping
}

func derefRelease(r *lifetime.ReleaseReport) []lifetime.ReleaseReport {
	if r == nil {
		return nil
	}
	return []lifetime.ReleaseReport{*r}
}

// reclamationInput is what the report is built from.
type reclamationInput struct {
	rep      *Report
	analysis *lifetime.Report
	plans    map[string]*reclaim.Plan
	attrs    []SiteAttribution
	allocs   map[string]*flow.AllocSite
	graph    *flow.Graph
	compiler *compilerView
	lines    *inventory
	// wholeProgram: every dependency was analysed.
	wholeProgram bool
}

// disprovedGuess is a site guessed to be on the stack that has profiled heap
// bytes. The guess was wrong or the bytes are another allocation's, so
// nothing is known about their lifetime.
func disprovedGuess(r ReclamationSite) ReclamationSite {
	if r.Primary != ReclaimStackEligible || r.Bytes == 0 && r.Objects == 0 {
		return r
	}
	r.Primary, r.Evidence, r.Placement, r.Opportunities, r.Obligations = ReclaimUnresolved, EvidenceNone, PlacementUnknown, nil, nil
	r.GCClass = strings.Replace(r.GCClass, "short_lived", "long_or_unknown_lived", 1)
	if len(r.Blockers) == 0 {
		r.Blockers = []Blocker{{Code: "stack_guess_disproved", Group: GroupDependency}}
	}
	r.PrimaryBlocker = r.Blockers[0].Code
	return r
}

// implicitClass is how an implicit operation counts: it has no analysed
// site, so no lifetime.
func implicitClass(s ImplicitAttribution) ReclamationSite {
	return ReclamationSite{AllocationID: s.ID, Function: s.Function, Position: s.Position, Heap: true,
		Primary: ReclaimImplicit, Evidence: EvidenceNone, GCClass: "unknown_type", PrimaryBlocker: "model_unsupported",
		Blockers: []Blocker{{Code: "model_unsupported", Group: GroupImplementation, Source: s.Class}}}
}

// sharedClass is the assessment that holds for the bytes whichever of the
// candidates made them, or false when they do not agree. Evidence must agree
// as well as class, so a lifetime is never claimed from the stronger of two
// candidates. Obligations and contributing blockers are the union: each may
// be outstanding.
func sharedClass(cands []ReclamationSite) (ReclamationSite, bool) {
	m := cands[0]
	m.Obligations, m.Blockers = nil, nil
	for _, c := range cands {
		if c.Primary != m.Primary || c.Evidence != m.Evidence {
			return ReclamationSite{}, false
		}
		if c.GCClass != m.GCClass {
			m.GCClass = "unknown_type"
		}
		if c.RetirementBoundary == "" {
			m.RetirementBoundary = ""
		}
		if c.PrimaryBlocker != m.PrimaryBlocker {
			m.PrimaryBlocker = "ambiguous_allocation_identity"
		}
		m.Opportunities = slices.DeleteFunc(slices.Clone(m.Opportunities), func(o string) bool { return !slices.Contains(c.Opportunities, o) })
		m.Obligations = appendNew(m.Obligations, c.Obligations...)
		for _, b := range c.Blockers {
			if !slices.ContainsFunc(m.Blockers, func(x Blocker) bool { return x.Code == b.Code }) {
				m.Blockers = append(m.Blockers, b)
			}
		}
	}
	return m, true
}

// buildReclamation classifies every analysed site and completes the
// denominator with implicit and unmatched profile cost.
func buildReclamation(in reclamationInput) *Reclamation {
	rep, attrs := in.rep, in.attrs
	rc := &Reclamation{
		Note: "analysis only: lifetime classes and hypothetical strategies; nothing here is implemented, proven or authorises reclamation",
	}
	byBytes := rep.Profile != nil && rep.Profile.AllocBytes > 0
	rc.WeightedBy = "sites"
	if byBytes {
		rc.WeightedBy = "bytes"
	}
	primary := map[string]*Weight{}
	outside := map[string]*Weight{}
	opps := map[string]*Weight{}
	evidence := map[string]*Weight{}
	blockers := map[string]*Weight{}
	blockerGroup := map[string]string{}
	groups := map[string]*Weight{}
	contributing := map[string]*Weight{}
	obligations := map[string]*Weight{}
	gc := map[string]*Weight{}
	unattributed := map[string]*Weight{}
	// established is the cost whose lifetime needs nothing more.
	var established Weight
	static := []string{ReclaimReusableStorage, ReclaimUniqueOwner, ReclaimTransferred, ReclaimBoundedBorrow}
	bump := func(m map[string]*Weight, k string, sites int, o, b int64) {
		w := m[k]
		if w == nil {
			w = &Weight{}
			m[k] = w
		}
		w.addCost(sites, o, b)
	}
	count := func(r ReclamationSite, sites int, o, b int64) {
		rc.Baseline.addCost(sites, o, b)
		bump(primary, r.Primary, sites, o, b)
		for _, c := range r.Opportunities {
			bump(opps, c, sites, o, b)
		}
		bump(evidence, r.Evidence, sites, o, b)
		if r.RetirementBoundary != "" {
			switch r.Evidence {
			case EvidenceStatic, EvidenceModelChecked:
				rc.CandidateRetirement.addCost(sites, o, b)
			case EvidenceConditional:
				rc.CandidateRetirementConditional.addCost(sites, o, b)
			default:
				rc.CandidateRetirementIncomplete.addCost(sites, o, b)
			}
		}
		if r.Evidence == EvidenceModelChecked {
			rc.IndependentlyEvaluated.addCost(sites, o, b)
		}
		if withoutLifetime(r.Primary) || r.Primary == ReclaimImplicit {
			group := GroupImplementation
			for i, x := range r.Blockers {
				blockerGroup[x.Code] = x.Group
				if x.Code == r.PrimaryBlocker {
					group = x.Group
				}
				if !slices.ContainsFunc(r.Blockers[:i], func(y Blocker) bool { return y.Code == x.Code }) {
					bump(contributing, x.Code, sites, o, b)
				}
			}
			bump(blockers, r.PrimaryBlocker, sites, o, b)
			blockerGroup[r.PrimaryBlocker] = group
			bump(groups, group, sites, o, b)
		}
		for _, c := range r.Obligations {
			bump(obligations, c, sites, o, b)
		}
		if len(r.Obligations) == 0 && slices.Contains(static, r.Primary) && (r.Evidence == EvidenceStatic || r.Evidence == EvidenceModelChecked) {
			established.addCost(sites, o, b)
		}
		bump(gc, r.GCClass, sites, o, b)
	}

	// Classify first: what a shared line costs depends on every candidate.
	sites := make([]ReclamationSite, len(in.analysis.Sites))
	for i, s := range in.analysis.Sites {
		alloc := in.allocs[s.ID]
		sites[i] = classifyReclamation(s, in.plans[s.ID], attrs[i], alloc, in.graph, in.compiler.placementOf(alloc, attrs[i].Heap))
	}
	var implicit []ImplicitAttribution
	if rep.Implicit != nil {
		implicit = slices.Clone(rep.Implicit.Sites)
	}
	// offHeap: the compiler rules out heap work and no profiled byte says
	// otherwise. A rewritten site is the rewrite's business, not placement's.
	offHeap := func(i int) bool {
		r := sites[i]
		return (r.Placement == PlacementEliminated || r.Placement == PlacementCompilerStack) &&
			attrs[i].Category != CategoryTransformed && r.Objects == 0 && r.Bytes == 0
	}
	ambiguous := Cost{}
	var shared []func()
	groupsByLine := slices.Clone(rep.ambiguousGroups)
	// unaccounted says why the bytes on the line of candidate n may be
	// something else's. A lifetime is a claim about every one of them, so all
	// that can allocate on the line must be known and must agree.
	unaccounted := func(n int) []string {
		position := ""
		if n < len(sites) {
			if position = sites[n].Position; claimsLifetime(sites[n].Primary) {
				all, why := in.lines.account(in.allocs[sites[n].AllocationID])
				cands := []ReclamationSite{sites[n]}
				for _, i := range all {
					cands = append(cands, sites[i])
				}
				if _, ok := sharedClass(cands); !ok {
					why = append(why, "an allocation of another class")
				}
				return why
			}
		} else {
			position = implicit[n-len(sites)].Position
		}
		if m := positionRe.FindStringSubmatch(position); m != nil {
			line, err := strconv.Atoi(m[2])
			if n < len(sites) && attrs[n].ProfileLine != 0 {
				line = attrs[n].ProfileLine
			}
			if err == nil && in.lines.foreign(filepath.Clean(m[1]), line) {
				return []string{"a heap variable that is no site"}
			}
		}
		return nil
	}
	// A lone site on a line with something else is not alone.
	take := func(n int, objects, bytes *int64) {
		if (*objects != 0 || *bytes != 0) && len(unaccounted(n)) > 0 {
			groupsByLine = append(groupsByLine, &ambiguousGroup{candidates: []int{n}, cost: Cost{Objects: *objects, Bytes: *bytes}})
			*objects, *bytes = 0, 0
		}
	}
	for i := range sites {
		take(i, &sites[i].Objects, &sites[i].Bytes)
	}
	for i := range implicit {
		take(len(sites)+i, &implicit[i].Objects, &implicit[i].Bytes)
	}
	for _, g := range groupsByLine {
		var left []int
		var cands []ReclamationSite
		line := AmbiguousLine{Objects: g.cost.Objects, Bytes: g.cost.Bytes}
		claimed := false
		for _, n := range g.candidates {
			if n < len(sites) && offHeap(n) {
				line.KeptOffHeap = append(line.KeptOffHeap, sites[n].AllocationID)
				continue
			}
			line.Unaccounted = appendNew(line.Unaccounted, unaccounted(n)...)
			left = append(left, n)
			if n < len(sites) {
				claimed = claimed || claimsLifetime(sites[n].Primary)
				cands = append(cands, sites[n])
			} else {
				cands = append(cands, implicitClass(implicit[n-len(sites)]))
			}
			line.Candidates = append(line.Candidates, cands[len(cands)-1].AllocationID)
		}
		if len(left) == 1 && len(line.Unaccounted) == 0 {
			rc.AmbiguousResolved.addCost(0, g.cost.Objects, g.cost.Bytes)
			n := left[0]
			shared = append(shared, func() {
				if n < len(sites) {
					sites[n].Objects += g.cost.Objects
					sites[n].Bytes += g.cost.Bytes
				} else {
					implicit[n-len(sites)].Objects += g.cost.Objects
					implicit[n-len(sites)].Bytes += g.cost.Bytes
				}
			})
			c := cands[0]
			c.Objects, c.Bytes = g.cost.Objects, g.cost.Bytes
			c = disprovedGuess(c)
			line.Class, line.Evidence, line.PrimaryBlocker, line.Blockers = c.Primary, c.Evidence, c.PrimaryBlocker, c.Blockers
			rc.AmbiguousLines = append(rc.AmbiguousLines, line)
			continue
		}
		for _, n := range left {
			if n < len(sites) {
				sites[n].AmbiguousIdentity = true
			}
		}
		// No candidate left means the profile contradicts the diagnostics.
		if len(left) > 0 && len(line.Unaccounted) == 0 {
			// Bytes disprove at least one of several stack guesses.
			if m, ok := sharedClass(cands); ok && m.Primary != ReclaimStackEligible {
				line.Class, line.Evidence, line.PrimaryBlocker, line.Blockers = m.Primary, m.Evidence, m.PrimaryBlocker, m.Blockers
				rc.AmbiguousClassKnown.addCost(0, g.cost.Objects, g.cost.Bytes)
				count(m, 0, g.cost.Objects, g.cost.Bytes)
				rc.AmbiguousLines = append(rc.AmbiguousLines, line)
				continue
			}
		}
		if claimed {
			rc.LifetimeWithheld.addCost(0, g.cost.Objects, g.cost.Bytes)
		}
		ambiguous.Objects += g.cost.Objects
		ambiguous.Bytes += g.cost.Bytes
		rc.AmbiguousLines = append(rc.AmbiguousLines, line)
	}
	sort.SliceStable(rc.AmbiguousLines, func(i, j int) bool { return rc.AmbiguousLines[i].Bytes > rc.AmbiguousLines[j].Bytes })
	for _, apply := range shared {
		apply()
	}
	for i := range sites {
		r := disprovedGuess(sites[i])
		// Outside the baseline only on the compiler's word. "Does not
		// escape" on a make of variable size is not that: it is heap
		// allocated above a small size.
		if offHeap(i) {
			r.Primary, r.Evidence = ReclaimCompilerStack, EvidenceNotApplicable
			if r.Placement == PlacementEliminated {
				r.Primary = ReclaimEliminated
			}
			rc.OutsideHeap.addCost(1, 0, 0)
			bump(outside, r.Primary, 1, 0, 0)
		} else {
			count(r, 1, r.Objects, r.Bytes)
		}
		rc.Sites = append(rc.Sites, r)
	}
	// Implicit heap operations: closures, boxing, append growth and others.
	for _, s := range implicit {
		if s.Escape != ImplicitHeap && s.Bytes == 0 {
			if s.Escape == ImplicitUnverified {
				rc.UnverifiedImplicitSites++
			}
			continue
		}
		count(implicitClass(s), 1, s.Objects, s.Bytes)
	}
	// Unmatched and ambiguous profile cost stays in the denominator.
	if byBytes {
		uo, ub := rep.UnmatchedObjects+ambiguous.Objects, rep.UnmatchedBytes+ambiguous.Bytes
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
			bump(contributing, code, 0, o, b)
			blockerGroup[code] = group
			bump(groups, group, 0, o, b)
		}
		cause("ambiguous_allocation_identity", GroupImplementation, ambiguous.Objects, ambiguous.Bytes)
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
	rc.OutsideHeapClasses = rows(outside, []string{ReclaimEliminated, ReclaimCompilerStack}, nil)
	rc.Opportunities = rows(opps, nil, nil)
	rc.Evidence = rows(evidence, nil, nil)
	rc.Blockers = rows(blockers, nil, blockerGroup)
	rc.BlockerGroups = rows(groups, nil, nil)
	rc.ContributingCodes = rows(contributing, nil, blockerGroup)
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
	withRegions := append(append([]string{}, static...), ReclaimRegion)
	withRuntime := append(append([]string{}, withRegions...), ReclaimRuntimeBookkeeping)
	strat := func(id, name string, classes, assumptions []string) Strategy {
		w := sum(classes...)
		return Strategy{ID: id, Name: name, Classes: classes, Assumptions: assumptions, Weight: w, Share: share(w)}
	}
	rc.Strategies = []Strategy{
		strat("A", "static lifetime inference only", static, []string{
			"no dynamic bookkeeping", "unconditional static conclusions only (conditional lifetimes and stack guesses excluded)",
			"candidate release points would still need independent verification before any reclamation"}),
		strat("B", "static inference plus inferred regions", withRegions, []string{
			"as A", "a region's members share one reclamation boundary; region bounded retention is not proven by the analyser"}),
		strat("C", "static inference plus runtime-assisted ownership", withRuntime, []string{
			"as B", "runtime bookkeeping (reference counting or goroutine-local ownership) for pointer-free objects handed between goroutines or stored in shared state",
			"pointer-containing shared objects are excluded: they may form cycles, which reference counting alone does not reclaim"}),
		strat("C+", "C plus accepted contract assumptions", append(append([]string{}, withRuntime...), ReclaimConditional), []string{
			"as C", "every external contract and library summary a site names is accepted as true"}),
	}
	d := strat("D", "hybrid compiler and tracing collector", withRuntime, []string{
		"as C for the covered weight", "the existing collector stays responsible for everything else"})
	d.Name = "hybrid compiler and tracing collector (weight covered by the compiler side; the collector keeps the rest)"
	rc.Strategies = append(rc.Strategies, d)
	rest := sum(ReclaimUnresolved, ReclaimImplicit, ReclaimUnmatched, ReclaimConditional, ReclaimStackEligible)
	// "Qualifies" is a claim about the whole program, so it needs a complete
	// account of it: every dependency analysed, a profile, a compiler
	// verdict for every implicit operation, and nothing still owed.
	var gaps []string
	if !in.wholeProgram {
		gaps = append(gaps, "dependencies are outside the analysis scope (use -scope=all)")
	}
	if !byBytes {
		gaps = append(gaps, "no allocation profile")
	}
	if rc.UnverifiedImplicitSites > 0 {
		gap := "implicit operations without a compiler verdict (use -escape=auto)"
		if rep.EscapeInfo != nil {
			gap = "implicit operations without a compiler verdict (the diagnostics given do not settle them; the compiler reports only on the packages named on the command line)"
		}
		gaps = append(gaps, gap)
	}
	if n := sum(ReclaimStackEligible).Sites; n > 0 {
		gaps = append(gaps, fmt.Sprintf("allocations only guessed to be on the stack: %d", n))
	}
	if n := sum(ReclaimRegion).Sites; n > 0 {
		gaps = append(gaps, fmt.Sprintf("region allocations without an established bound: %d", n))
	}
	if n := sum(ReclaimRuntimeBookkeeping).Sites; n > 0 {
		gaps = append(gaps, fmt.Sprintf("allocations that would need runtime bookkeeping, which does not exist: %d", n))
	}
	owing := 0
	for _, r := range rc.Sites {
		if r.Evidence != EvidenceNotApplicable && r.Evidence != EvidenceSSAGuess && len(r.Obligations) > 0 {
			owing++
		}
	}
	if owing > 0 {
		gaps = append(gaps, fmt.Sprintf("baseline allocations with outstanding obligations: %d", owing))
	}
	ok := len(gaps) == 0 && rest.Sites == 0 && rest.Bytes == 0
	rc.Strategies = append(rc.Strategies, Strategy{ID: "E", Name: "strict GC-free compilation", Classes: static, Weight: established, Share: share(established),
		Assumptions: []string{
			"counts only allocations with an unconditional lifetime and no outstanding obligation",
			"the program qualifies only if that is every allocation: none unresolved, implicit, unmatched, conditional, regional or bookkept"},
		Applicable: &ok, Unestablished: gaps})
	return rc
}
