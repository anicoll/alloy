// Package coverage reports allocation-weighted ownership coverage by
// combining the analyser's static, site-level decisions with a Go
// allocation (pprof) profile. Static site coverage, dynamic object
// coverage, allocated-byte coverage and checked-byte coverage are kept
// separate. Profile samples that match zero or multiple heap sites are
// preserved as unmatched or ambiguous rather than dropped.
package coverage

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/google/pprof/profile"
	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/attribution"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/loopown"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/reuse"
)

// Classification categories. checked is deliberately separate from
// candidate: v1 candidates carry pending checks, so checked counts are
// normally zero until a candidate has been fully discharged.
const (
	CategoryCandidate = "candidate"
	CategoryChecked   = "checked"
	CategoryRegion    = "region_candidate"
	// CategoryIteration: a loop allocation proved confined to one iteration
	// (statically or under listed assumptions); see internal/iterlife.
	CategoryIteration = "iteration_candidate"
	CategoryUnknown   = "unknown"
	// CategoryStack: the stock compiler reports the allocation does not
	// escape, so it is not heap work and offers no incremental opportunity.
	CategoryStack = "stack"
	// CategoryTransformed: `golife reuse` rewrote the site (its own proof,
	// independent of the analyser's decision).
	CategoryTransformed = "transformed"
)

var categories = []string{CategoryCandidate, CategoryChecked, CategoryRegion, CategoryIteration, CategoryUnknown, CategoryStack, CategoryTransformed}

// ProfileInfo describes the allocation profile used for dynamic and
// byte weighting. AllocObjects/AllocBytes are the profile totals
// across all samples, including ambiguous and unmatched samples.
type ProfileInfo struct {
	Path         string `json:"path"`
	Samples      int    `json:"samples"`
	AllocObjects int64  `json:"alloc_objects"`
	AllocBytes   int64  `json:"alloc_bytes"`
	// Period is the profile's sampling period in bytes; only 1 is exact.
	Period          int64  `json:"period"`
	SamplingWarning string `json:"sampling_warning,omitempty"`
}

// PatternRank ranks one unsupported reason by attributed allocation
// cost (bytes first when a profile is supplied, then sites).
type PatternRank struct {
	Reason    string   `json:"reason"`
	Sites     int      `json:"sites"`
	Objects   int64    `json:"objects"`
	Bytes     int64    `json:"bytes"`
	ByteShare *float64 `json:"byte_share,omitempty"`
}

// SiteAttribution records the profile attribution for one static site.
type SiteAttribution struct {
	ID       string `json:"id"`
	Function string `json:"function"`
	Position string `json:"position,omitempty"`
	// ProfileLine is the line whose samples belong to the site, if it is not
	// the line of Position (see flow.AllocSite).
	ProfileLine int    `json:"profile_line,omitempty"`
	Decision    string `json:"decision"`
	Category    string `json:"category"`
	Heap        bool   `json:"heap"`
	Objects     int64  `json:"objects"`
	Bytes       int64  `json:"bytes"`
	// InlineCallers are the functions the site's code was inlined into
	// (from pprof inline frames), and InlinedBytes the bytes whose sample
	// carried such a chain.
	InlineCallers []string `json:"inline_callers,omitempty"`
	InlinedBytes  int64    `json:"inlined_bytes,omitempty"`
	// EscapeDiagnostics are compiler `-gcflags=-m` messages matched
	// to this site by exact file:line:col (empty without -escape).
	EscapeDiagnostics []string `json:"escape_diagnostics,omitempty"`
	// TransformedConditional marks a transformed site whose rewrite relies
	// on a trusted assumption (-trust-io-contract); it is counted apart from
	// unconditional rewrites in the pipeline.
	TransformedConditional bool `json:"transformed_conditional,omitempty"`
}

// Report is the machine-readable coverage report (schema v1).
type Report struct {
	Tool          string         `json:"tool"`
	SchemaVersion int            `json:"schema_version"`
	Version       string         `json:"version"`
	Fingerprint   string         `json:"fingerprint"`
	Build         load.BuildInfo `json:"build"`
	Profile       *ProfileInfo   `json:"profile,omitempty"`
	EscapeInfo    *EscapeInfo    `json:"escape_info,omitempty"`

	StaticSites          int `json:"static_sites"`
	HeapSites            int `json:"heap_sites"`
	ExcludedNonHeapSites int `json:"excluded_non_heap_sites"`

	SitesByCategory map[string]int `json:"sites_by_category"`
	// TransformedConditionalSites counts transformed sites (any heap
	// status) whose rewrite relies on a trusted assumption; they are inside
	// the transformed category, and apart from automatically_optimised.
	TransformedConditionalSites int              `json:"transformed_conditional_sites,omitempty"`
	ObjectsByCategory           map[string]int64 `json:"objects_by_category"`
	BytesByCategory             map[string]int64 `json:"bytes_by_category"`

	// UnmatchedByKind splits unmatched samples into compiler-generated
	// wrappers, the Go runtime, and everything else.
	UnmatchedByKind map[string]Cost `json:"unmatched_by_kind,omitempty"`
	// unmatchedCauses refines UnmatchedByKind's "other" for the reclamation
	// report (reflection, out of scope) without changing the published kinds.
	unmatchedCauses map[string]Cost
	// ambiguousGroups keeps the candidates behind AmbiguousBytes, for the
	// reclamation report. The published ambiguous totals do not use it.
	ambiguousGroups []*ambiguousGroup
	// tiny holds the sites whose line made a 16-byte block, for the
	// reclamation report.
	tiny map[int]bool
	// InlinedBytes counts matched bytes whose samples carried inline frames.
	InlinedBytes int64 `json:"inlined_bytes,omitempty"`

	Runtime *RuntimeInfo `json:"runtime,omitempty"`

	// Implicit lists the allocating operations that are not analysed sites
	// (closures, boxing, append growth and others). They are in no category
	// and no site count; profile cost joined to them is counted here.
	Implicit *ImplicitInventory `json:"implicit_allocations,omitempty"`

	TransformedByteCoverage *float64 `json:"transformed_byte_coverage,omitempty"`
	// Bounds bracket each byte coverage by the unattributed samples: the low
	// end counts only matched bytes, the high end assumes every ambiguous and
	// unmatched byte would have landed in the category.
	AllocatedByteBounds   *Bounds `json:"allocated_byte_bounds,omitempty"`
	CheckedByteBounds     *Bounds `json:"checked_byte_bounds,omitempty"`
	TransformedByteBounds *Bounds `json:"transformed_byte_bounds,omitempty"`

	AmbiguousObjects int64 `json:"ambiguous_objects"`
	AmbiguousBytes   int64 `json:"ambiguous_bytes"`
	UnmatchedObjects int64 `json:"unmatched_objects"`
	UnmatchedBytes   int64 `json:"unmatched_bytes"`

	CandidateSiteCoverage *float64 `json:"candidate_site_coverage,omitempty"`
	DynamicObjectCoverage *float64 `json:"dynamic_object_coverage,omitempty"`
	AllocatedByteCoverage *float64 `json:"allocated_byte_coverage,omitempty"`
	CheckedByteCoverage   *float64 `json:"checked_byte_coverage,omitempty"`

	// CandidateAssumptionDependentSites counts the sites inside
	// CandidateSiteCoverage that rest on a trusted assumption;
	// CandidateSiteCoverageUnconditional is the ratio without them.
	CandidateAssumptionDependentSites  int      `json:"candidate_assumption_dependent_sites"`
	CandidateSiteCoverageUnconditional *float64 `json:"candidate_site_coverage_unconditional,omitempty"`

	Pipeline *Pipeline `json:"pipeline,omitempty"`
	// Reclamation is the deterministic reclamation feasibility report
	// (analysis only; issue #128).
	Reclamation *Reclamation `json:"reclamation,omitempty"`

	UnsupportedPatterns []PatternRank     `json:"unsupported_patterns,omitempty"`
	SiteAttributions    []SiteAttribution `json:"site_attributions,omitempty"`
}

// ambiguousGroup is profile cost whose line holds several allocations.
// candidates index the site attributions, then the implicit sites.
type ambiguousGroup struct {
	candidates []int
	cost       Cost
}

// Cost is an object/byte pair.
type Cost struct {
	Objects int64 `json:"objects"`
	Bytes   int64 `json:"bytes"`
}

// Bounds is an inclusive coverage interval.
type Bounds struct {
	Low  float64 `json:"low"`
	High float64 `json:"high"`
}

// RuntimeMetrics are totals sampled from runtime/metrics around a
// workload, an independent baseline for the sampled profile.
type RuntimeMetrics struct {
	AllocBytes   uint64 `json:"alloc_bytes_total"`
	AllocObjects uint64 `json:"alloc_objects_total"`
}

// RuntimeInfo relates the sampled profile to runtime totals. A ratio far
// from 1 means the profile's scaled estimate is a poor stand-in for the
// real allocation volume.
type RuntimeInfo struct {
	Path               string  `json:"path"`
	AllocBytes         uint64  `json:"alloc_bytes"`
	AllocObjects       uint64  `json:"alloc_objects"`
	ProfileByteRatio   float64 `json:"profile_byte_ratio,omitempty"`
	ProfileObjectRatio float64 `json:"profile_object_ratio,omitempty"`
	// Candidate/transformed byte coverage against the runtime total.
	AllocatedByteCoverage   *float64 `json:"allocated_byte_coverage,omitempty"`
	TransformedByteCoverage *float64 `json:"transformed_byte_coverage,omitempty"`
}

// Options selects the optional dynamic evidence fused into a
// coverage report: an allocation profile and/or compiler escape
// diagnostics (a captured -gcflags=-m file, or "auto" to run the
// compiler).
type Options struct {
	ProfilePath string
	EscapePath  string
	// RuntimeMetricsPath is a JSON RuntimeMetrics file from the workload.
	RuntimeMetricsPath string
	// Transform runs the restricted reuse transformer and classifies the
	// sites it rewrites as transformed.
	Transform bool
	// TrustIOContract is passed to the transformer (see reuse.Options).
	TrustIOContract bool
	// Pipeline adds the allocation-weighted reclamation funnel built from the
	// reclamation plans. NativePlanPath optionally supplies native plan
	// verification (`run -shadow=native -plan=reclaim -format=json` output).
	Pipeline       bool
	NativePlanPath string
	// Reclamation adds the analysis-only deterministic reclamation
	// feasibility classification (issue #128).
	Reclamation bool
}

// Build runs the lifetime analyser over prog and, when profilePath is
// non-empty, attributes that allocation profile to its heap sites.
func Build(prog *load.Program, version, profilePath string) (*Report, error) {
	return BuildWithOptions(prog, version, Options{ProfilePath: profilePath})
}

// BuildWithOptions is Build with optional escape-diagnostic fusion.
// It builds a shared analysis context; callers running several
// analyses over one load should use BuildWithOptionsCtx.
func BuildWithOptions(prog *load.Program, version string, opts Options) (*Report, error) {
	return BuildWithOptionsCtx(analysis.BuildForReport(prog), version, opts)
}

// BuildWithOptionsCtx is BuildWithOptions over an existing shared
// context, running one lifetime analysis for the whole report.
func BuildWithOptionsCtx(ctx *analysis.Context, version string, opts Options) (*Report, error) {
	prog := ctx.Prog
	profilePath := opts.ProfilePath
	analysis := lifetime.AnalyseWith(ctx, version)
	allocByID := map[string]*flow.AllocSite{}
	for _, site := range ctx.AllocSites() {
		allocByID[site.ID] = site
	}

	rep := &Report{
		Tool:              "golife",
		SchemaVersion:     1,
		Version:           version,
		Fingerprint:       prog.Fingerprint,
		Build:             prog.Build,
		SitesByCategory:   map[string]int{},
		ObjectsByCategory: map[string]int64{},
		BytesByCategory:   map[string]int64{},
	}
	for _, c := range categories {
		rep.SitesByCategory[c] = 0
		rep.ObjectsByCategory[c] = 0
		rep.BytesByCategory[c] = 0
	}

	attributions := make([]SiteAttribution, 0, len(analysis.Sites))
	profileFunc := make([]string, len(analysis.Sites))
	for i, site := range analysis.Sites {
		rep.StaticSites++
		profileFunc[i] = profileFunctionName(site.Function, allocByID[site.ID])
		heap := isHeapSite(allocByID[site.ID])
		attributions = append(attributions, SiteAttribution{
			ID: site.ID, Function: site.Function, Position: site.Position,
			Decision: site.Decision, Category: categoryOf(site), Heap: heap,
		})
		if a := allocByID[site.ID]; a != nil {
			attributions[i].ProfileLine = a.ProfileLine
		}
		if !heap {
			rep.ExcludedNonHeapSites++
		}
	}

	var diags []EscapeDiagnostic
	if opts.EscapePath != "" {
		d, source, err := loadEscapeDiagnostics(prog, opts.EscapePath)
		if err != nil {
			return nil, err
		}
		diags = d
		rep.attributeEscapeDiagnostics(source, diags, analysis.Sites, attributions)
	}
	implicitSites, excluded := ctx.Graph.ImplicitSites()
	var explicit []string
	scratch := make([]bool, len(analysis.Sites))
	for i, site := range analysis.Sites {
		if a := allocByID[site.ID]; a != nil && flow.AppendScratch(a) {
			scratch[i] = true
			continue
		}
		explicit = append(explicit, site.Position)
	}
	implicit := ClassifyImplicit(prog, implicitSites, explicit, diags)
	if profilePath != "" {
		implicitFuncs := make([]string, len(implicit))
		for i, s := range implicitSites {
			implicitFuncs[i] = mainProfileName(implicit[i].Function, s.Function)
		}
		if err := rep.attributeProfile(profilePath, profileFunc, attributions, scratch, implicitFuncs, implicit, analysedPackages(prog)); err != nil {
			return nil, err
		}
	}
	rep.Implicit = newImplicitInventory(implicit, excluded)
	if opts.Transform {
		transformed, err := transformedPositions(prog, version, opts.TrustIOContract)
		if err != nil {
			return nil, err
		}
		for i := range attributions {
			if conditional, ok := transformed[attributions[i].Position]; ok {
				attributions[i].Category = CategoryTransformed
				attributions[i].TransformedConditional = conditional
				if conditional {
					rep.TransformedConditionalSites++
				}
			}
		}
	}
	// A site the compiler keeps on the stack is not heap work, whatever the
	// analyser concluded; a transformed site stays transformed.
	for i := range attributions {
		attr := &attributions[i]
		if attr.Category != CategoryTransformed && attr.Heap && compilerKeepsOnStack(attr) {
			attr.Category = CategoryStack
		}
	}

	patterns := map[string]*PatternRank{}
	relevant := 0
	for i, attr := range attributions {
		if !attr.Heap {
			continue
		}
		rep.HeapSites++
		rep.SitesByCategory[attr.Category]++
		rep.ObjectsByCategory[attr.Category] += attr.Objects
		rep.BytesByCategory[attr.Category] += attr.Bytes
		if attr.Category != CategoryStack {
			relevant++
		}
		switch attr.Category {
		case CategoryTransformed:
			// The rewrite's own proof decides, not the analyser's basis.
			if attr.TransformedConditional {
				rep.CandidateAssumptionDependentSites++
			}
		case CategoryCandidate, CategoryChecked, CategoryIteration:
			if analysis.Sites[i].Assurance.Basis == lifetime.BasisConditional {
				rep.CandidateAssumptionDependentSites++
			}
		}
		if attr.Category == CategoryUnknown {
			reason := dominantReason(analysis.Sites[i])
			pr := patterns[reason]
			if pr == nil {
				pr = &PatternRank{Reason: reason}
				patterns[reason] = pr
			}
			pr.Sites++
			pr.Objects += attr.Objects
			pr.Bytes += attr.Bytes
		}
	}
	rep.SiteAttributions = attributions
	if opts.Pipeline || opts.NativePlanPath != "" {
		pl, err := buildPipeline(ctx, analysis, version, attributions, rep.Profile, opts.NativePlanPath)
		if err != nil {
			return nil, err
		}
		rep.Pipeline = pl
	}

	if opts.Reclamation {
		plans := map[string]*reclaim.Plan{}
		for i, p := range reclaim.BuildFrom(analysis, ctx, version).Plans {
			askShared(loopown.For(ctx), analysis.Sites[i], &p, allocByID[p.AllocationID])
			plans[p.AllocationID] = &p
		}
		allocs := make([]*flow.AllocSite, len(analysis.Sites))
		for i, s := range analysis.Sites {
			allocs[i] = allocByID[s.ID]
		}
		view := newCompilerView(prog, diags, opts.EscapePath == "auto")
		lines := newInventory(prog, view, allocs, openInstances(loopown.For(ctx)))
		lines.tiny = rep.tiny
		rep.Reclamation = buildReclamation(reclamationInput{
			rep: rep, analysis: analysis, plans: plans, attrs: attributions, allocs: allocByID, graph: ctx.Graph,
			compiler: view, lines: lines,
			wholeProgram: prog.ScopeResult != nil && prog.ScopeResult.Mode == load.ScopeAll && !prog.ScopeResult.LimitHit,
		})
	}

	if relevant > 0 {
		covered := rep.SitesByCategory[CategoryCandidate] + rep.SitesByCategory[CategoryChecked] + rep.SitesByCategory[CategoryTransformed] + rep.SitesByCategory[CategoryIteration]
		cand := float64(covered) / float64(relevant)
		rep.CandidateSiteCoverage = &cand
		uncond := float64(covered-rep.CandidateAssumptionDependentSites) / float64(relevant)
		rep.CandidateSiteCoverageUnconditional = &uncond
	}
	if rep.Profile != nil {
		total := rep.Profile.AllocBytes
		if rep.Profile.AllocObjects > 0 {
			v := float64(rep.ObjectsByCategory[CategoryCandidate]+rep.ObjectsByCategory[CategoryChecked]+rep.ObjectsByCategory[CategoryTransformed]+rep.ObjectsByCategory[CategoryIteration]) / float64(rep.Profile.AllocObjects)
			rep.DynamicObjectCoverage = &v
		}
		if total > 0 {
			cb := rep.BytesByCategory[CategoryCandidate] + rep.BytesByCategory[CategoryChecked] + rep.BytesByCategory[CategoryTransformed] + rep.BytesByCategory[CategoryIteration]
			chk := rep.BytesByCategory[CategoryChecked]
			tr := rep.BytesByCategory[CategoryTransformed]
			unattributed := rep.AmbiguousBytes + rep.UnmatchedBytes
			frac := func(n int64) *float64 { v := float64(n) / float64(total); return &v }
			bound := func(n int64) *Bounds {
				return &Bounds{Low: float64(n) / float64(total), High: float64(n+unattributed) / float64(total)}
			}
			rep.AllocatedByteCoverage, rep.CheckedByteCoverage, rep.TransformedByteCoverage = frac(cb), frac(chk), frac(tr)
			rep.AllocatedByteBounds, rep.CheckedByteBounds, rep.TransformedByteBounds = bound(cb), bound(chk), bound(tr)
		}
	}
	if opts.RuntimeMetricsPath != "" {
		if err := rep.attachRuntime(opts.RuntimeMetricsPath); err != nil {
			return nil, err
		}
	}

	ranks := make([]PatternRank, 0, len(patterns))
	for _, pr := range patterns {
		if rep.Profile != nil && rep.Profile.AllocBytes > 0 {
			share := float64(pr.Bytes) / float64(rep.Profile.AllocBytes)
			pr.ByteShare = &share
		}
		ranks = append(ranks, *pr)
	}
	sort.Slice(ranks, func(i, j int) bool {
		if ranks[i].Bytes != ranks[j].Bytes {
			return ranks[i].Bytes > ranks[j].Bytes
		}
		if ranks[i].Sites != ranks[j].Sites {
			return ranks[i].Sites > ranks[j].Sites
		}
		return ranks[i].Reason < ranks[j].Reason
	})
	rep.UnsupportedPatterns = ranks
	return rep, nil
}

// compilerKeepsOnStack reports whether the compiler diagnostics for the
// site say it does not escape and never say it does.
func compilerKeepsOnStack(attr *SiteAttribution) bool {
	noEscape, heap := false, false
	for _, m := range attr.EscapeDiagnostics {
		switch classifyEscape(m) {
		case EscapeNoEscape:
			noEscape = true
		case EscapeHeap:
			heap = true
		}
	}
	return noEscape && !heap
}

// transformedPositions runs the same engine as the default `golife reuse`
// (analyser reclamation plans) and accepts an assumption only when the caller
// passed its flag. The value says whether the rewrite relies on an
// assumption (RPT-011); the legacy engine is not used, because it rewrote
// sites the default engine declines. It has a context of its own: the
// report's covers functions that `golife reuse` does not look at.
func transformedPositions(prog *load.Program, version string, trustIO bool) (map[string]bool, error) {
	own := *prog
	ctx := analysis.Build(&own)
	opts := reuse.Options{TrustIOContract: trustIO, Plans: reclaim.BuildFrom(lifetime.AnalyseWith(ctx, version), ctx, version)}
	if trustIO {
		opts.AcceptAssumptions = []string{"io_no_retain"}
	}
	res, err := reuse.Transform(ctx.Prog.Packages, opts)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, s := range res.Sites {
		if s.Transformed {
			out[s.Position] = s.Assumption != ""
		}
	}
	return out, nil
}

func (rep *Report) attachRuntime(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var m RuntimeMetrics
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("parse runtime metrics: %w", err)
	}
	if m.AllocBytes == 0 {
		return fmt.Errorf("runtime metrics %s: alloc_bytes_total is missing or zero", path)
	}
	info := &RuntimeInfo{Path: path, AllocBytes: m.AllocBytes, AllocObjects: m.AllocObjects}
	if rep.Profile != nil {
		info.ProfileByteRatio = float64(rep.Profile.AllocBytes) / float64(m.AllocBytes)
		if m.AllocObjects > 0 {
			info.ProfileObjectRatio = float64(rep.Profile.AllocObjects) / float64(m.AllocObjects)
		}
		cb := rep.BytesByCategory[CategoryCandidate] + rep.BytesByCategory[CategoryChecked] + rep.BytesByCategory[CategoryTransformed] + rep.BytesByCategory[CategoryIteration]
		a := float64(cb) / float64(m.AllocBytes)
		t := float64(rep.BytesByCategory[CategoryTransformed]) / float64(m.AllocBytes)
		info.AllocatedByteCoverage, info.TransformedByteCoverage = &a, &t
	}
	rep.Runtime = info
	return nil
}

func categoryOf(site lifetime.SiteReport) string {
	switch site.Decision {
	case lifetime.DecisionCandidate:
		if len(site.PendingChecks) == 0 {
			return CategoryChecked
		}
		return CategoryCandidate
	case lifetime.DecisionRegionCandidate:
		return CategoryRegion
	case lifetime.DecisionIterationCandidate:
		return CategoryIteration
	default:
		return CategoryUnknown
	}
}

func isHeapSite(site *flow.AllocSite) bool {
	if site == nil || site.Value == nil {
		return false
	}
	switch v := site.Value.(type) {
	case *ssa.Alloc:
		return v.Heap
	case *ssa.MakeSlice, *ssa.MakeMap, *ssa.MakeChan:
		return true
	default:
		return false
	}
}

// dominantReason picks the unsupported-pattern reason for a site.
// Concrete provenance blockers (escapes) take precedence over
// aggregate proof-condition failures that merely restate them.
func dominantReason(site lifetime.SiteReport) string {
	blockerCodes := map[string]bool{
		"analysis_limit_exceeded": true, "append_may_replace": true,
		"channel_reference_transfer": true, "closure_capture_escape": true,
		"deferred_use": true, "dynamic_call": true, "interface_box": true,
		"panic_escape": true, "prints_reference": true,
		"returned_to_unknown_caller": true, "select_participation": true,
		"store_escape": true, "store_to_map": true,
		"unmodelled_builtin": true, "unmodelled_callee": true,
		"unmodelled_use": true,
	}
	for _, r := range site.Reasons {
		if blockerCodes[r.Code] {
			return r.Code
		}
	}
	for _, r := range site.Reasons {
		switch r.Code {
		case "", "no_blockers", "not_in_loop", "supported_site_kind", "single_result_transfer":
			continue
		}
		return r.Code
	}
	return "unknown"
}

func (rep *Report) attributeProfile(profilePath string, siteFuncs []string, attributions []SiteAttribution, scratch []bool, implicitFuncs []string, implicit []ImplicitAttribution, analysed map[string]bool) error {
	f, err := os.Open(profilePath)
	if err != nil {
		return err
	}
	defer f.Close()
	prof, err := profile.Parse(f)
	if err != nil {
		return fmt.Errorf("parse allocation profile: %w", err)
	}
	objectsIdx, err := sampleIndex(prof, "alloc_objects")
	if err != nil {
		return err
	}
	bytesIdx, err := sampleIndex(prof, "alloc_space")
	if err != nil {
		return err
	}
	rep.Profile = &ProfileInfo{Path: profilePath, Samples: len(prof.Sample), Period: prof.Period, SamplingWarning: attribution.SamplingWarning(prof)}

	index := map[string][]int{}
	for i := range siteFuncs {
		if !attributions[i].Heap || scratch[i] {
			continue
		}
		// Index under the profile's name and the SSA name (synthetic
		// profiles and non-main packages use the import path).
		for _, name := range []string{siteFuncs[i], attributions[i].Function} {
			key, ok := siteKey(name, attributions[i].Position, attributions[i].ProfileLine)
			if !ok {
				continue
			}
			if len(index[key]) > 0 && index[key][len(index[key])-1] == i {
				continue
			}
			index[key] = append(index[key], i)
		}
	}
	// Implicit operations follow the explicit sites in the index, so a line
	// holding both is ambiguous. Those the compiler keeps off the heap
	// cannot have allocated and are left out.
	for i := range implicit {
		if implicit[i].Escape == ImplicitStack {
			continue
		}
		n := len(attributions) + i
		for _, name := range []string{implicitFuncs[i], implicit[i].Function} {
			key, ok := siteKey(name, implicit[i].Position, 0)
			if !ok {
				continue
			}
			if len(index[key]) > 0 && index[key][len(index[key])-1] == n {
				continue
			}
			index[key] = append(index[key], n)
		}
	}
	rep.UnmatchedByKind = map[string]Cost{}
	rep.unmatchedCauses = map[string]Cost{}
	rep.tiny = map[int]bool{}
	groups := map[string]*ambiguousGroup{}

	for _, sample := range prof.Sample {
		if objectsIdx >= len(sample.Value) || bytesIdx >= len(sample.Value) {
			continue
		}
		objects := sample.Value[objectsIdx]
		bytes := sample.Value[bytesIdx]
		rep.Profile.AllocObjects += objects
		rep.Profile.AllocBytes += bytes

		key, ok := sampleKey(sample)
		matches := []int(nil)
		if ok {
			matches = index[key]
		}
		if tinyBlock(sample, objects, bytes) {
			for _, n := range matches {
				rep.tiny[n] = true
			}
		}
		switch len(matches) {
		case 0:
			rep.UnmatchedObjects += objects
			rep.UnmatchedBytes += bytes
			add := func(m map[string]Cost, kind string) {
				c := m[kind]
				c.Objects += objects
				c.Bytes += bytes
				m[kind] = c
			}
			kind := unmatchedKind(sample)
			add(rep.UnmatchedByKind, kind)
			add(rep.unmatchedCauses, unmatchedCauseOf(sample, kind, analysed))
		case 1:
			if n := matches[0] - len(attributions); n >= 0 {
				implicit[n].Objects += objects
				implicit[n].Bytes += bytes
				if len(inlineCallers(sample)) > 0 {
					rep.InlinedBytes += bytes
				}
				break
			}
			attr := &attributions[matches[0]]
			attr.Objects += objects
			attr.Bytes += bytes
			if callers := inlineCallers(sample); len(callers) > 0 {
				attr.InlinedBytes += bytes
				rep.InlinedBytes += bytes
				attr.InlineCallers = mergeSorted(attr.InlineCallers, callers)
			}
		default:
			rep.AmbiguousObjects += objects
			rep.AmbiguousBytes += bytes
			g := groups[key]
			if g == nil {
				g = &ambiguousGroup{candidates: matches}
				groups[key] = g
				rep.ambiguousGroups = append(rep.ambiguousGroups, g)
			}
			g.cost.Objects += objects
			g.cost.Bytes += bytes
		}
	}
	return nil
}

// tinyBlock reports a sample of 16-byte blocks. The runtime packs smaller
// objects without pointers into such a block, which the profile charges to the
// line that opened it and which lives as long as any of them (mallocgcTiny in
// runtime/malloc.go).
func tinyBlock(sample *profile.Sample, objects, bytes int64) bool {
	const size = 16
	if label := sample.NumLabel["bytes"]; len(label) > 0 {
		return slices.Contains(label, size)
	}
	return objects > 0 && bytes <= size*objects
}

func sampleIndex(prof *profile.Profile, typeName string) (int, error) {
	for i, st := range prof.SampleType {
		if st.Type == typeName {
			return i, nil
		}
	}
	return -1, fmt.Errorf("allocation profile has no %q sample type", typeName)
}

var positionRe = regexp.MustCompile(`^(.*):([0-9]+):([0-9]+)$`)

// siteKey is the join key of a site at position whose samples are charged to
// profileLine, or to the line of position if that is 0.
func siteKey(function, position string, profileLine int) (string, bool) {
	m := positionRe.FindStringSubmatch(position)
	if m == nil || function == "" {
		return "", false
	}
	line, err := strconv.Atoi(m[2])
	if err != nil {
		return "", false
	}
	if profileLine != 0 {
		line = profileLine
	}
	return keyOf(function, filepath.Base(m[1]), line), true
}

func sampleKey(sample *profile.Sample) (string, bool) {
	for _, loc := range sample.Location {
		for _, line := range loc.Line {
			if line.Function == nil {
				continue
			}
			return keyOf(line.Function.Name, path.Base(line.Function.Filename), int(line.Line)), true
		}
	}
	return "", false
}

func keyOf(function, file string, line int) string {
	return normalizeFunction(function) + "|" + file + "|" + strconv.Itoa(line)
}

// closureSuffix matches SSA's anonymous-function suffix, "$1" or "$1$2".
var closureSuffix = regexp.MustCompile(`(\$[0-9]+)+`)

// closureName rewrites SSA's "$1$2" into the profile's ".func1.2": the
// compiler names the first-level closure of a function "func1" and nested
// ones by a bare index.
func closureName(suffix string) string {
	parts := strings.Split(strings.TrimPrefix(suffix, "$"), "$")
	var sb strings.Builder
	for i, p := range parts {
		if i == 0 {
			sb.WriteString(".func" + p)
		} else {
			sb.WriteString("." + p)
		}
	}
	return sb.String()
}

// normalizeFunction reconciles SSA Function.String forms such as
// "pkg.T.Method" with pprof names such as "pkg.(*T).Method".
func normalizeFunction(name string) string {
	name = attribution.StripTypeArgs(strings.TrimSpace(name))
	name = closureSuffix.ReplaceAllStringFunc(name, closureName)
	// The pointer marker goes first: SSA writes "(*pkg.T).M" and pprof
	// "pkg.(*T).M".
	name = strings.ReplaceAll(name, "(*", "(")
	name = strings.ReplaceAll(name, ").", ".")
	name = strings.TrimPrefix(name, "(")
	name = strings.ReplaceAll(name, "(", "")
	name = strings.ReplaceAll(name, ")", "")
	return name
}

// inlineCallers returns the functions the sample's innermost frame was
// inlined into. pprof lists a location's inline chain innermost first.
func inlineCallers(sample *profile.Sample) []string {
	for _, loc := range sample.Location {
		if len(loc.Line) == 0 {
			continue
		}
		var out []string
		for _, line := range loc.Line[1:] {
			if line.Function != nil {
				out = append(out, normalizeFunction(line.Function.Name))
			}
		}
		return out
	}
	return nil
}

func mergeSorted(a, b []string) []string {
	seen := map[string]bool{}
	for _, x := range a {
		seen[x] = true
	}
	for _, x := range b {
		if !seen[x] {
			seen[x] = true
			a = append(a, x)
		}
	}
	sort.Strings(a)
	return a
}

// Unmatched kinds. Compiler-generated wrappers and the runtime allocate on
// the program's behalf but have no source allocation site of their own.
const (
	UnmatchedCompilerGenerated = "compiler_generated"
	UnmatchedRuntime           = "runtime"
	UnmatchedOther             = "other"
)

func unmatchedKind(sample *profile.Sample) string {
	for _, loc := range sample.Location {
		for _, line := range loc.Line {
			if line.Function == nil {
				continue
			}
			name, file := line.Function.Name, line.Function.Filename
			switch {
			case file == "<autogenerated>", strings.HasSuffix(name, "-fm"),
				strings.Contains(name, ".gowrap"), strings.Contains(name, ".deferwrap"):
				return UnmatchedCompilerGenerated
			case strings.HasPrefix(name, "runtime."), strings.HasPrefix(name, "internal/runtime"):
				return UnmatchedRuntime
			}
			return UnmatchedOther
		}
	}
	return UnmatchedOther
}

// profileFunctionName is the name a runtime profile uses for a site's
// function. Profiles name a main package "main" whatever its import path,
// while SSA uses the import path.
func profileFunctionName(function string, site *flow.AllocSite) string {
	if site == nil || site.Value == nil {
		return function
	}
	return mainProfileName(function, site.Value.Parent())
}

func mainProfileName(function string, fn *ssa.Function) string {
	// A generic instantiation has no package of its own; its origin does,
	// and so does the origin of a function literal's outermost parent.
	for fn != nil && fn.Pkg == nil {
		if o := fn.Origin(); o != nil && o != fn {
			fn = o
		} else {
			fn = fn.Parent()
		}
	}
	if fn == nil || fn.Pkg == nil || fn.Pkg.Pkg.Name() != "main" {
		return function
	}
	return strings.Replace(function, fn.Pkg.Pkg.Path(), "main", 1)
}
