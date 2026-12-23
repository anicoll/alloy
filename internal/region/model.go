// Package region infers aggregate ownership: groups of allocations that
// share one bounded lifetime and could be managed together (issue #46).
//
// The analysis is a flow-insensitive, field-insensitive points-to pass per
// function. It records which allocation holds a reference to which other
// allocation, which references leave the group (returned, stored in globals
// or through parameters, captured, sent, handed to unknown callees), and
// which references enter it from outside. A region plan is derived from the
// resulting ownership graph and reports, independently:
//
//   - ownership closure   (is every member reachable only through the roots?),
//   - lifetime safety     (does anything outlive the region boundary?),
//   - bounded retention   (is the region itself held by something long lived?),
//   - reclamation progress (is there a release point that ends the region?),
//   - transformation eligibility (may a backend act on it?).
//
// A static ownership cycle is only a candidate-discovery signal. It never
// establishes closure: every region, cyclic or not, must pass the same
// independent escape and alias checks.
//
// Nothing here frees memory. A plan is an explanation of what a restricted
// backend could safely reuse; the Go garbage collector stays in charge.
package region

import (
	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/load"
)

// SchemaVersion is the region report schema version.
const SchemaVersion = 1

// Property values. "proven" is relative to the modelled subset.
const (
	Proven      = "proven"
	Conditional = "conditional"
	Unknown     = "unknown"
)

// Eligibility values for a region transformation.
const (
	Eligible            = "eligible"
	EligibleConditional = "conditional"
	Declined            = "declined"
)

// Lifetime scopes of a region.
const (
	ScopeIteration     = "iteration"
	ScopeFunction      = "function"
	ScopeReturned      = "returned_aggregate" // lifetime decided by callers
	ScopeLoopCarried   = "loop_carried"       // survives its creating iteration
	ScopeUnbounded     = "unbounded"          // held by something long lived
	ScopeUnknown       = "unknown"
	KindAggregate      = "aggregate"        // holder graph with a root
	KindCohort         = "iteration_cohort" // siblings sharing one iteration
	KindConsumer       = "consumer"         // fresh result of an in-scope producer
	MultiplicityOne    = "one"
	MultiplicityMany   = "many"
	RoleRoot           = "root"
	RoleMember         = "member"
	AliasReturned      = "returned"
	AliasGlobal        = "global"
	AliasParameter     = "parameter_memory"
	AliasClosure       = "closure_capture"
	AliasChannel       = "channel_send"
	AliasGoroutine     = "goroutine"
	AliasUnknownCall   = "unknown_call"
	AliasCalleeRetains = "callee_retains"
	AliasBoxed         = "interface_value"
	AliasMap           = "map_store"
	AliasPanic         = "panic_value"
)

// Decline categories (a superset of the §8 categories of issue #44).
const (
	CatEscapingChild    = "escaping_child"
	CatExternalAlias    = "external_alias"
	CatConcurrentAlias  = "concurrent_alias"
	CatUnknownCall      = "unknown_call_effect"
	CatLoopCarried      = "loop_carried"
	CatSpansRegions     = "spans_regions"
	CatPointerRegion    = "pointer_containing_region"
	CatUnboundedRetain  = "unbounded_retention"
	CatReturnedFromHere = "returned_aggregate"
	CatNoRelease        = "no_release_point"
	CatNotReclaimable   = "not_reclaimable"
)

// Member is one allocation site in a region. A site inside a loop can stand
// for many dynamic objects (Multiplicity).
type Member struct {
	Site         string `json:"site"`
	Position     string `json:"position"`
	Kind         string `json:"kind"`
	Object       string `json:"object"`
	Elem         string `json:"elem,omitempty"`
	Role         string `json:"role"`
	Multiplicity string `json:"multiplicity"`
	PointerFree  bool   `json:"pointer_free"`
	LastUse      string `json:"last_use,omitempty"`
	// Holds lists the members this site holds references to.
	Holds []string `json:"holds,omitempty"`
	// HoldsMore is how many more there are.
	HoldsMore int `json:"holds_more,omitempty"`
}

// The longest lists in a report. In a function in which everything leads to
// everything they would grow with the square of its size. The decision is made
// before anything is left out, and there is a decline for every reason.
const (
	maxHolds  = 8
	maxListed = 32
)

// Omitted is how many entries of a region the report leaves out.
type Omitted struct {
	Borrowed        int `json:"borrowed,omitempty"`
	ExternalAliases int `json:"external_aliases,omitempty"`
	LoopCarried     int `json:"loop_carried,omitempty"`
	SlotReplacement int `json:"slot_replacement,omitempty"`
}

// shorten cuts the long lists of p.
func (p *Plan) shorten() {
	for i := range p.Members {
		m := &p.Members[i]
		m.Holds, m.HoldsMore = firstOf(m.Holds, maxHolds)
	}
	p.Borrowed, p.Omitted.Borrowed = firstOf(p.Borrowed, maxListed)
	p.ExternalAliases, p.Omitted.ExternalAliases = firstOf(p.ExternalAliases, maxListed)
}

// firstOf returns the first most entries of list and how many it leaves out.
func firstOf[T any](list []T, most int) ([]T, int) {
	if len(list) <= most {
		return list, 0
	}
	return list[:most:most], len(list) - most
}

// Borrowed is external storage referenced from inside the region. It is not
// reclaimed with the region.
type Borrowed struct {
	Source   string `json:"source"`
	Holder   string `json:"holder"`
	Position string `json:"position,omitempty"`
	// Valid says whether the borrowed storage is known to outlive the
	// region: parameters and globals do for function-scoped regions.
	Valid string `json:"valid"`
}

// Alias is an external reference to region-owned storage, or a path by
// which region-owned storage leaves the region.
type Alias struct {
	Kind     string `json:"kind"`
	Site     string `json:"site"`
	Child    bool   `json:"child"`
	Position string `json:"position,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// Cycle is a static strongly connected component of the ownership graph.
type Cycle struct {
	Sites []string `json:"sites"`
	// RuntimeTopology marks a cycle whose edges are created under loops or
	// conditions: the static component is a may-cycle.
	RuntimeTopology bool   `json:"runtime_topology"`
	Note            string `json:"note"`
}

// Properties are the independent safety and effectiveness properties.
type Properties struct {
	OwnershipClosure    string `json:"ownership_closure"`
	LifetimeSafety      string `json:"lifetime_safety"`
	BoundedRetention    string `json:"bounded_retention"`
	ReclamationProgress string `json:"reclamation_progress"`
	Eligibility         string `json:"transformation_eligibility"`
}

// Lifetime is the inferred common lifetime.
type Lifetime struct {
	Scope string         `json:"scope"`
	Loop  *iterlife.Loop `json:"loop,omitempty"`
}

// ReleasePoint is where the region logically ends.
type ReleasePoint struct {
	Kind     string `json:"kind"` // iteration_end, last_use, caller
	Position string `json:"position,omitempty"`
}

// Obligation is a proof obligation of the region.
type Obligation struct {
	Code   string `json:"code"`
	Status string `json:"status"` // satisfied, failed, pending
	Detail string `json:"detail,omitempty"`
}

// Decline is one reason a transformation is not authorised.
type Decline struct {
	Category string `json:"category"`
	Code     string `json:"code"`
	Detail   string `json:"detail,omitempty"`
	Position string `json:"position,omitempty"`
}

// Retention reports how long region storage outlives its individual last
// uses, measured statically in source lines (dynamic values come from
// native verification).
type Retention struct {
	RegionRelease string  `json:"region_release,omitempty"`
	MaxGapLines   int     `json:"max_gap_lines"`
	MeanGapLines  float64 `json:"mean_gap_lines"`
}

// Plan is the region plan (the RegionPlan of issue #46 §2).
type Plan struct {
	ID       string `json:"id"`
	Function string `json:"function"`
	Kind     string `json:"kind"`

	Roots           []string `json:"roots"`
	Members         []Member `json:"members"`
	Borrowed        []Borrowed
	ExternalAliases []Alias        `json:"external_aliases,omitempty"`
	Cycles          []Cycle        `json:"cycles,omitempty"`
	Lifetime        Lifetime       `json:"lifetime"`
	Releases        []ReleasePoint `json:"releases,omitempty"`
	Obligations     []Obligation   `json:"obligations,omitempty"`
	Assumptions     []string       `json:"assumptions,omitempty"`
	Strategy        string         `json:"strategy"`
	Properties      Properties     `json:"properties"`
	Declines        []Decline      `json:"declines,omitempty"`
	Retention       *Retention     `json:"retention,omitempty"`
	// Producers are the regions, in callees, whose returned root this
	// region consumes.
	Producers []string `json:"producers,omitempty"`
	// Cohort links an iteration-confined region to the cohort it is part of.
	Cohort string `json:"cohort,omitempty"`
	// Omitted counts what the lists above leave out.
	Omitted Omitted `json:"omitted,omitzero"`
	// AllocatedBytesPerInstance is filled by evaluation tooling.
}

// Summary counts regions.
type Summary struct {
	Regions     int `json:"regions"`
	Eligible    int `json:"eligible"`
	Conditional int `json:"conditional"`
	Declined    int `json:"declined"`
	Cyclic      int `json:"cyclic"`
}

// Report is the machine-readable output.
type Report struct {
	Tool          string         `json:"tool"`
	SchemaVersion int            `json:"schema_version"`
	Version       string         `json:"version"`
	Fingerprint   string         `json:"fingerprint"`
	Build         load.BuildInfo `json:"build"`
	Regions       []Plan         `json:"regions"`
	Summary       Summary        `json:"summary"`
}
