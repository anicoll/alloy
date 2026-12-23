// Package reclaim defines the reclamation plan: the single, machine-readable
// description of what Alloy has concluded about one allocation and what a
// backend may do with it. Analysis produces plans; the static checker, the
// native validator, the bounded verifier and the transformation backend
// consume them, so all of them speak about the same allocation identity.
//
// A plan separates four things that must not be conflated:
//
//   - what the analyser inferred (ownership, lifetime, releases, aliases),
//   - what is still owed (obligations) and what is merely believed
//     (assumptions, with their evidence),
//   - what independent verification has observed (verification), and
//   - why a transformation was declined (declines).
//
// Nothing in a plan is a proof by itself: a conditional plan depends on its
// assumptions, and native or bounded verification results never discharge a
// static obligation.
package reclaim

import (
	gotypes "go/types"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/loopown"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/typedreset"
)

// SchemaVersion is the plan JSON schema version.
const SchemaVersion = 1

// Strategy is what a backend may do with the allocation.
type Strategy string

// Strategies. `golife reuse` transforms BufferReuse plans, and TypedReuse
// plans with -typed (its region and slot reuse come from their own analyses).
// The other strategies are reported so coverage can account for them.
const (
	RetainGC        Strategy = "retain_gc"
	StackAllocation Strategy = "stack_allocation"
	BufferReuse     Strategy = "buffer_reuse"
	// TypedReuse is storage reuse for a typed, possibly pointer-containing
	// allocation (issue #78): the lifetime result is the same as for a
	// buffer, the storage strategy is a typed variable reset by assignment.
	TypedReuse           Strategy = "typed_reuse"
	RegionReuse          Strategy = "region_reuse"
	DeterministicRelease Strategy = "deterministic_release"
)

// Ownership classifies who owns the allocation's objects.
type Ownership string

// Ownership kinds.
const (
	OwnedByIteration Ownership = "iteration_local"
	OwnedByFunction  Ownership = "function_local"
	OwnedByRegion    Ownership = "region_owned"
	OwnedElsewhere   Ownership = "escaping_or_shared"
	OwnedUnknown     Ownership = "unknown"
	OwnedByStack     Ownership = "stack"
)

// LifetimeScope is the boundary that ends the allocation's objects.
type LifetimeScope string

// Lifetime scopes.
const (
	ScopeIteration LifetimeScope = "iteration"
	ScopeFunction  LifetimeScope = "function"
	ScopeRegion    LifetimeScope = "region"
	ScopeUnbounded LifetimeScope = "unbounded"
	ScopeUnknown   LifetimeScope = "unknown"
)

// Static verification status of the plan's lifetime claim.
const (
	StaticSatisfied   = "satisfied"   // all obligations discharged without assumptions
	StaticConditional = "conditional" // discharged only under listed assumptions
	StaticPending     = "pending"     // candidate with checks outstanding (older analyser decisions)
	StaticFailed      = "failed"      // an obligation failed
	StaticNone        = "none"        // no lifetime inferred
)

// Native and bounded verification statuses.
const (
	NotRun        = "not_run"
	ObservedClean = "observed_clean" // executed paths showed no violation; not a proof
	Violated      = "violated"
	// Unvalidated: the run left statements unobserved, so it cannot vouch
	// for the plan.
	Unvalidated = "unvalidated"
)

// Position locates an allocation.
type Position struct {
	Position string `json:"position"`
	Function string `json:"function"`
	Kind     string `json:"kind"`
	Object   string `json:"object"`
	Elem     string `json:"elem,omitempty"`
}

// Lifetime is the inferred lifetime boundary.
type Lifetime struct {
	Scope LifetimeScope  `json:"scope"`
	Loop  *iterlife.Loop `json:"loop,omitempty"`
}

// ReleasePoint is where a logical object ends (or storage may be reused).
type ReleasePoint struct {
	Kind     string `json:"kind"` // iteration_end, last_use
	Position string `json:"position,omitempty"`
	Function string `json:"function,omitempty"`
}

// Verification records independent evidence, kept apart from the static
// result.
type Verification struct {
	Static  string `json:"static"`
	Native  string `json:"native"`
	Bounded string `json:"bounded"`
	Detail  string `json:"detail,omitempty"`
}

// Decline is one reason the plan does not authorise a transformation.
type Decline struct {
	Category string `json:"category"`
	Code     string `json:"code"`
	Detail   string `json:"detail,omitempty"`
	Position string `json:"position,omitempty"`
}

// Plan is the reclamation plan for one allocation.
type Plan struct {
	AllocationID string   `json:"allocation_id"`
	Allocation   Position `json:"allocation"`

	Ownership Ownership `json:"ownership"`
	Lifetime  Lifetime  `json:"lifetime"`
	Strategy  Strategy  `json:"strategy"`

	// Aliases are the values referring to the allocation's backing storage,
	// tracked independently of slice headers.
	Aliases     []iterlife.Alias      `json:"aliases,omitempty"`
	Releases    []ReleasePoint        `json:"releases,omitempty"`
	Obligations []iterlife.Obligation `json:"obligations,omitempty"`
	Assumptions []iterlife.Assumption `json:"assumptions,omitempty"`
	Calls       []iterlife.CallUse    `json:"calls,omitempty"`
	Copies      []iterlife.CopyUse    `json:"copies,omitempty"`

	Verification Verification `json:"verification"`
	// Requirements are checks the transformation backend must enforce
	// independently of the lifetime result.
	Requirements []string  `json:"transformation_requirements,omitempty"`
	Declines     []Decline `json:"declines,omitempty"`

	// Typed is the type-aware reset plan of a typed allocation. It is set
	// whether or not the type is supported, so a decline names its type.
	Typed *TypedPlan `json:"typed,omitempty"`

	// AnalyserDecision is the lifetime analyser's decision for the site.
	AnalyserDecision string `json:"analyser_decision"`
}

// Eligible reports whether a backend may transform the plan, given whether
// it accepts conditional (assumption-dependent) plans.
func (p *Plan) Eligible(acceptConditional bool) bool {
	if p.Strategy != BufferReuse {
		return false
	}
	switch p.Verification.Static {
	case StaticSatisfied:
		return true
	case StaticConditional:
		return acceptConditional
	}
	return false
}

// TypedPlan is what a typed-reuse backend needs beyond the lifetime proof.
// Ownership and lifetime stay in the plan; nothing here selects slabs, pools
// or any physical layout: the strategy is one typed Go variable.
type TypedPlan struct {
	// Shape is "record" (a struct allocation) or "slice" (make of a
	// pointer-containing element type).
	Shape string `json:"shape"`
	// Type is the allocated type: the struct, or the slice's element.
	Type  string            `json:"type"`
	Reset *typedreset.Reset `json:"reset"`
	// Keepable names the slice fields of a record whose arrays the shared
	// ownership decision lets the backend use again.
	Keepable []string `json:"-"`
}

// EligibleTyped reports whether a typed backend may transform the plan.
func (p *Plan) EligibleTyped(acceptConditional bool) bool {
	if p.Strategy != TypedReuse || p.Typed == nil || !p.Typed.Reset.Supported() {
		return false
	}
	switch p.Verification.Static {
	case StaticSatisfied:
		return true
	case StaticConditional:
		return acceptConditional
	}
	return false
}

// Summary counts plans.
type Summary struct {
	Plans       int `json:"plans"`
	TypedReuse  int `json:"typed_reuse,omitempty"`
	BufferReuse int `json:"buffer_reuse"`
	Conditional int `json:"conditional"`
	Declined    int `json:"declined"`
}

// Set is the machine-readable output: every allocation's plan.
type Set struct {
	Tool          string         `json:"tool"`
	SchemaVersion int            `json:"schema_version"`
	Version       string         `json:"version"`
	Fingerprint   string         `json:"fingerprint"`
	Build         load.BuildInfo `json:"build"`
	Plans         []Plan         `json:"plans"`
	Summary       Summary        `json:"summary"`
}

// ByPosition indexes plans by allocation position.
func (s *Set) ByPosition() map[string]*Plan {
	m := map[string]*Plan{}
	for i := range s.Plans {
		m[s.Plans[i].Allocation.Position] = &s.Plans[i]
	}
	return m
}

// BackendRequirements are the semantic checks every BufferReuse backend
// must enforce regardless of what the analyser proved.
var BackendRequirements = []string{
	"zero_initialisation",
	"length_and_capacity",
	"nil_versus_non_nil",
	"single_evaluation_of_length",
	"negative_length_panic",
	"integer_conversion_and_overflow",
	"bounded_retained_capacity",
	"allocation_fallback",
	"observable_identity",
}

// Build analyses prog and returns one plan per allocation site. It
// builds a shared analysis context and one lifetime report; callers
// that already hold a context or a report should use BuildWith or
// BuildFrom so the model checker does not run twice.
func Build(prog *load.Program, version string) *Set {
	ctx := analysis.Build(prog)
	return BuildFrom(lifetime.AnalyseWith(ctx, version), ctx, version)
}

// BuildWith is Build over an existing shared context.
func BuildWith(ctx *analysis.Context, version string) *Set {
	return BuildFrom(lifetime.AnalyseWith(ctx, version), ctx, version)
}

// BuildFrom derives plans from an existing lifetime report over the
// context it was computed from. It rebuilds no graph and runs no
// model check.
func BuildFrom(rep *lifetime.Report, ctx *analysis.Context, version string) *Set {
	prog := ctx.Prog
	siteByID := map[string]*flow.AllocSite{}
	for _, s := range ctx.AllocSites() {
		siteByID[s.ID] = s
	}
	set := &Set{Tool: "golife", SchemaVersion: SchemaVersion, Version: version, Fingerprint: prog.Fingerprint, Build: prog.Build}
	topts := typedreset.Options{Finalized: finalizedTypes(prog)}
	auth := loopown.For(ctx)
	for _, sr := range rep.Sites {
		p := FromSiteWith(sr, siteByID[sr.ID], topts)
		p.authorise(auth, siteByID[sr.ID])
		set.Plans = append(set.Plans, p)
	}
	for _, p := range set.Plans {
		set.Summary.Plans++
		switch {
		case p.Strategy == BufferReuse && p.Verification.Static == StaticConditional:
			set.Summary.BufferReuse++
			set.Summary.Conditional++
		case p.Strategy == BufferReuse:
			set.Summary.BufferReuse++
		case p.Strategy == TypedReuse:
			set.Summary.TypedReuse++
		default:
			set.Summary.Declined++
		}
	}
	return set
}

// FromSite converts an analyser site verdict into a plan.
func FromSite(sr lifetime.SiteReport, site *flow.AllocSite) Plan {
	return FromSiteWith(sr, site, typedreset.Options{})
}

// FromSiteWith is FromSite with program-wide facts about types.
func FromSiteWith(sr lifetime.SiteReport, site *flow.AllocSite, topts typedreset.Options) Plan {
	p := Plan{
		AllocationID: sr.ID,
		Allocation:   Position{Position: sr.Position, Function: sr.Function, Kind: sr.Kind, Object: sr.Object},
		Lifetime:     Lifetime{Scope: ScopeUnknown},
		Ownership:    OwnedUnknown,
		Strategy:     RetainGC,
		Verification: Verification{Static: StaticNone, Native: NotRun, Bounded: NotRun},

		AnalyserDecision: sr.Decision,
	}
	if site != nil {
		p.Allocation.Elem = elemType(site)
	}
	switch sr.Decision {
	case lifetime.DecisionIterationCandidate:
		iv := sr.Iteration
		p.Ownership = OwnedByIteration
		p.Lifetime = Lifetime{Scope: ScopeIteration, Loop: iv.Loop}
		p.Aliases, p.Obligations, p.Assumptions, p.Calls, p.Copies = iv.Aliases, iv.Obligations, iv.Assumptions, iv.Calls, iv.Copies
		for _, r := range iv.Releases {
			p.Releases = append(p.Releases, ReleasePoint{Kind: r.Kind, Position: r.Position, Function: sr.Function})
		}
		p.Verification.Static = StaticSatisfied
		if iv.Eligibility == iterlife.Conditional {
			p.Verification.Static = StaticConditional
			p.Verification.Detail = "eligible only under the listed trusted assumptions"
		}
		if t, shape := typedSite(site); t != nil {
			applyTyped(&p, t, shape, topts)
			break
		}
		if site != nil && elemHasPointer(site) {
			p.Declines = append(p.Declines, Decline{Category: iterlife.CatUnsupportedTransform, Code: "pointer_elements", Detail: "storage reuse is restricted to pointer-free elements", Position: sr.Position})
			p.Strategy = RetainGC
			break
		}
		p.Strategy = BufferReuse
		p.Requirements = append([]string{}, BackendRequirements...)
	case lifetime.DecisionCandidate:
		p.Ownership, p.Lifetime.Scope = OwnedByFunction, ScopeFunction
		p.Strategy = DeterministicRelease
		p.Verification.Static = StaticPending
		p.Verification.Detail = "candidate release with pending checks: " + strings.Join(sr.PendingChecks, ", ")
		for _, r := range sr.Releases {
			p.Releases = append(p.Releases, ReleasePoint{Kind: "last_use", Position: r.Position, Function: r.Function})
		}
		p.Declines = append(p.Declines, Decline{Category: iterlife.CatUnsupportedTransform, Code: "no_backend", Detail: "no transformation backend consumes deterministic-release candidates"})
	case lifetime.DecisionRegionCandidate:
		if sr.Iteration != nil && sr.Iteration.Eligibility == iterlife.Ineligible {
			// A loop buffer whose iteration confinement failed must not be
			// reused, whatever the region heuristic says.
			p.Ownership = OwnedElsewhere
			p.Lifetime = Lifetime{Scope: ScopeUnbounded, Loop: sr.Iteration.Loop}
			p.Verification.Static = StaticFailed
			p.Declines = declinesFor(sr)
			break
		}
		p.Ownership, p.Lifetime.Scope = OwnedByRegion, ScopeRegion
		p.Strategy = RegionReuse
		p.Verification.Static = StaticPending
		p.Declines = append(p.Declines, Decline{Category: iterlife.CatUnsupportedTransform, Code: "no_backend", Detail: "region reuse is reported only; no backend exists"})
	default:
		if sr.Strategy == lifetime.StrategyStackOrEliminated {
			p.Ownership, p.Lifetime.Scope, p.Strategy = OwnedByStack, ScopeFunction, StackAllocation
			break
		}
		p.Declines = declinesFor(sr)
		if sr.Iteration != nil && sr.Iteration.Eligibility == iterlife.Ineligible {
			p.Verification.Static = StaticFailed
			p.Ownership = OwnedElsewhere
			p.Lifetime = Lifetime{Scope: ScopeUnbounded, Loop: sr.Iteration.Loop}
		}
	}
	sort.SliceStable(p.Declines, func(i, j int) bool { return p.Declines[i].Position < p.Declines[j].Position })
	return p
}

// operations names, for each strategy a loop backend acts on, the shared
// strategy and the operation it asks for.
var operations = map[Strategy][2]string{
	BufferReuse: {ownership.Bytes, "replace-make-with-reuse"},
	TypedReuse:  {ownership.Typed, "reset-typed-value"},
}

// authorise puts a plan that this package would let a backend act on to the
// shared ownership decision (issue #171). It can only take eligibility away:
// the plan declines with the named blockers, or becomes conditional on an
// assumption the decision rests on. Every reader of the plan sees the result.
func (p *Plan) authorise(auth *loopown.Authority, site *flow.AllocSite) {
	op, asks := operations[p.Strategy]
	if !asks {
		return
	}
	own := ownership.Obligation{Name: ownership.NotLoopCarried, Proof: "iteration_confinement"}
	for _, as := range p.Assumptions {
		own.Assumes = append(own.Assumes, as.Code)
	}
	var ans loopown.Answer
	if site == nil {
		ans.Open = []ownership.Blocker{{Name: ownership.NoDecision, Source: ownership.SourceID, Position: p.Allocation.Position}}
	} else {
		ans = auth.Allocation(site, op[0], op[1], own)
	}
	if len(ans.Open) > 0 {
		for _, b := range ans.Open {
			d := Decline{Category: categoryOfBlocker(b.Name), Code: b.Name, Detail: loopown.Detail(b), Position: b.Position}
			if !slices.Contains(p.Declines, d) {
				p.Declines = append(p.Declines, d)
			}
		}
		p.Strategy, p.Ownership, p.Requirements = RetainGC, OwnedUnknown, nil
		p.Verification.Static, p.Verification.Detail = StaticFailed, "the shared ownership decision declines"
		return
	}
	if p.Strategy == TypedReuse {
		p.Typed.Keepable = auth.KeepableFields(site)
	}
	for _, code := range ans.Assumes {
		if !slices.ContainsFunc(p.Assumptions, func(as iterlife.Assumption) bool { return as.Code == code }) {
			p.Assumptions = append(p.Assumptions, loopown.Assumption(code, p.Allocation.Position))
			p.Verification.Static, p.Verification.Detail = StaticConditional, "eligible only under the listed trusted assumptions"
		}
	}
}

// declinesFor maps a site's failures into decline categories: the
// per-iteration reasons when a loop analysis ran, otherwise the general
// analyser's blockers.
func declinesFor(sr lifetime.SiteReport) []Decline {
	var out []Decline
	if sr.Iteration != nil {
		for _, r := range sr.Iteration.Reasons {
			out = append(out, Decline{Category: r.Category, Code: r.Code, Detail: r.Detail, Position: r.Position})
		}
		if len(out) > 0 {
			return out
		}
	}
	seen := map[string]bool{}
	for _, r := range sr.Reasons {
		cat := categoryOfBlocker(r.Code)
		if cat == "" || seen[r.Code+r.Position] {
			continue
		}
		seen[r.Code+r.Position] = true
		out = append(out, Decline{Category: cat, Code: r.Code, Detail: r.Detail, Position: r.Position})
	}
	return out
}

// categoryOfBlocker maps an analyser blocker/condition code to a decline
// category. Pure bookkeeping conditions map to no category.
func categoryOfBlocker(code string) string {
	switch code {
	case "unmodelled_callee", "dynamic_call", "unmodelled_builtin", "unmodelled_use", "analysis_limit_exceeded",
		ownership.CalleeRetains, ownership.CalleeUnknown, ownership.SummaryNotConverged, ownership.CallersNotAnalysed,
		loopown.InstantiationNotAnalysed, loopown.TestsNotAnalysed, loopown.TestFilesChangeCallee:
		return iterlife.CatUnknownCallEffect
	case "store_escape", "store_to_map", "interface_box", "append_may_replace", "returned_to_unknown_caller", "prints_reference":
		return iterlife.CatUnresolvedBacking
	case "closure_capture_escape", "channel_reference_transfer", "select_participation",
		ownership.Captured, ownership.Spawned, ownership.CalleeSpawns:
		return iterlife.CatConcurrentAlias
	case "deferred_use":
		return iterlife.CatUnsupportedControlFlow
	case "panic_escape":
		return iterlife.CatUnresolvedPanicPath
	case ownership.ExternalContract:
		return iterlife.CatUnverifiedContract
	case "not_in_loop":
		return ""
	}
	return iterlife.CatUnresolvedBacking
}

// elem returns the element type of the allocated buffer, or nil.
func elem(site *flow.AllocSite) gotypes.Type {
	switch x := site.Instr.(type) {
	case *ssa.MakeSlice:
		if sl, ok := x.Type().Underlying().(*gotypes.Slice); ok {
			return sl.Elem()
		}
	case *ssa.Alloc:
		if p, ok := x.Type().Underlying().(*gotypes.Pointer); ok {
			if arr, ok := p.Elem().Underlying().(*gotypes.Array); ok {
				return arr.Elem()
			}
		}
	}
	return nil
}

func elemType(site *flow.AllocSite) string {
	if t := elem(site); t != nil {
		return t.String()
	}
	return ""
}

func elemHasPointer(site *flow.AllocSite) bool {
	t := elem(site)
	return t == nil || flow.TypeHasPointer(t)
}

// typedSite returns the allocated type and shape when the site is a typed
// allocation the typed strategy covers: a struct record, or a slice or array
// whose element holds references. Pointer-free slices of scalars stay with
// buffer reuse.
func typedSite(site *flow.AllocSite) (gotypes.Type, string) {
	if site == nil {
		return nil, ""
	}
	switch x := site.Instr.(type) {
	case *ssa.Alloc:
		p, ok := x.Type().Underlying().(*gotypes.Pointer)
		if !ok {
			return nil, ""
		}
		// Constant-size array allocations are compiler temporaries
		// (variadic arguments, slice literals); they stay declined.
		if _, ok := p.Elem().Underlying().(*gotypes.Struct); ok {
			return p.Elem(), "record"
		}
	case *ssa.MakeSlice:
		if sl, ok := x.Type().Underlying().(*gotypes.Slice); ok && flow.TypeHasPointer(sl.Elem()) {
			return sl.Elem(), "slice"
		}
	}
	return nil, ""
}

// applyTyped records the reset plan and selects the typed strategy, or
// declines with the reason the type is unsupported.
func applyTyped(p *Plan, t gotypes.Type, shape string, topts typedreset.Options) {
	r := typedreset.For(t, topts)
	p.Typed = &TypedPlan{Shape: shape, Type: t.String(), Reset: r}
	if !r.Supported() {
		for _, d := range r.Declines {
			p.Declines = append(p.Declines, Decline{Category: iterlife.CatUnsupportedTransform, Code: "unsupported_type_" + d.Code, Detail: d.Detail, Position: p.Allocation.Position})
		}
		p.Strategy = RetainGC
		return
	}
	p.Strategy = TypedReuse
	p.Requirements = append(append([]string{}, TypedRequirements...), r.Obligations...)
}

// TypedRequirements are the semantic checks every typed backend must
// enforce regardless of what the analyser proved.
var TypedRequirements = []string{
	"whole_value_reset_by_assignment",
	"original_literal_reevaluated_each_iteration",
	"single_evaluation_of_initialisers",
	"observable_identity",
	"allocation_fallback",
	"no_unsafe_reinterpretation",
	"ordinary_typed_go_source",
}

// finalizedTypes collects the types a finalizer, cleanup or weak pointer is
// attached to anywhere in the loaded program.
func finalizedTypes(prog *load.Program) map[string]bool {
	out := map[string]bool{}
	if prog == nil || prog.SSA == nil {
		return out
	}
	for fn := range ssautil.AllFunctions(prog.SSA) {
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				call, ok := ins.(*ssa.Call)
				if !ok {
					continue
				}
				callee := call.Common().StaticCallee()
				if callee == nil || callee.Pkg == nil {
					continue
				}
				switch callee.Pkg.Pkg.Path() + "." + callee.Name() {
				case "runtime.SetFinalizer", "runtime.AddCleanup", "weak.Make":
					if len(call.Common().Args) == 0 {
						continue
					}
					a := call.Common().Args[0]
					if mi, ok := a.(*ssa.MakeInterface); ok {
						a = mi.X
					}
					if p, ok := a.Type().Underlying().(*gotypes.Pointer); ok {
						out[p.Elem().String()] = true
					}
				}
			}
		}
	}
	return out
}
