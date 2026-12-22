// Package lifetime turns allocation sites into release obligations and
// release candidates: for each site it runs the provenance walk, asks
// the independent checker to validate a release point, and emits a
// stable, explainable report. Candidates are kept separate from
// checked proofs — in v1 every candidate still lists pending checks
// (panic-path cleanup, lowered pointer liveness), and any failed
// condition or blocker makes the site unknown with a witness path.
package lifetime

import (
	"fmt"
	"go/token"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/check"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/load"
)

// Decision values for a site.
const (
	DecisionCandidate = "candidate"
	// DecisionRegionCandidate marks a loop allocation site whose
	// cohort has a bounded, closed lifetime through a single root
	// but whose per-iteration/region release (e.g. freeing a linked
	// list as one cohort at the root's last use) is not yet proved.
	// No release point is emitted; pending checks list what remains.
	DecisionRegionCandidate = "region_candidate"
	DecisionUnknown         = "unknown"
	// DecisionIterationCandidate marks a loop allocation whose objects are
	// proved confined to one iteration (internal/iterlife), so one physical
	// buffer can back every iteration. Static or conditional eligibility is
	// in SiteReport.Iteration; the backend still enforces its own
	// transformation-specific checks (PendingChecks).
	DecisionIterationCandidate = "iteration_candidate"
)

// IterationPendingChecks lists what an iteration candidate leaves to the
// transformation backend.
var IterationPendingChecks = []string{"transformation_backend_checks"}

// RegionPendingChecks lists what a region candidate has not proved.
var RegionPendingChecks = []string{"region_or_per_iteration_lifetime", "traversal_termination", "bounded_lifetime", "panic_cleanup", "lowered_pointer_liveness"}

// PendingChecks lists what a v1 candidate has not yet proved.
var PendingChecks = []string{"panic_cleanup", "lowered_pointer_liveness"}

// Strategy values preserved distinctly in every report (issue #9 §7).
// A candidate strategy is a proposed deterministic release, not an
// executed free; unknown sites explicitly fall back to tracing GC.
const (
	StrategyDeterministicCandidate = "deterministic_reclamation_candidate"
	StrategyRegionCandidate        = "region_candidate"
	StrategyTracingGC              = "tracing_gc_fallback"
	StrategyStackOrEliminated      = "stack_or_eliminated"
	StrategyBufferReuse            = "buffer_reuse_candidate"
)

func strategyFor(site *flow.AllocSite, decision string) string {
	if alloc, ok := site.Value.(*ssa.Alloc); ok && !alloc.Heap {
		return StrategyStackOrEliminated
	}
	switch decision {
	case DecisionCandidate:
		return StrategyDeterministicCandidate
	case DecisionRegionCandidate:
		return StrategyRegionCandidate
	case DecisionIterationCandidate:
		return StrategyBufferReuse
	default:
		return StrategyTracingGC
	}
}

// Property values recorded independently for every site (issue #9 §3).
// "proven" is always relative to the modelled subset and the site's
// pending checks; a candidate is not a general soundness proof.
const (
	PropertyProven  = "proven"
	PropertyUnknown = "unknown"
	// PropertyConditional is proven only under listed trusted assumptions.
	PropertyConditional = "conditional"
)

// Properties separates lifetime safety from retention and reclamation
// effectiveness. In particular, a region candidate can prove safe
// retention and ownership closure while bounded retention and
// reclamation progress remain unknown.
type Properties struct {
	LifetimeSafety      string `json:"lifetime_safety"`
	OwnershipClosure    string `json:"ownership_closure"`
	BoundedRetention    string `json:"bounded_retention"`
	ReclamationProgress string `json:"reclamation_progress"`
}

func candidateProperties() Properties {
	return Properties{
		LifetimeSafety:      PropertyProven,
		OwnershipClosure:    PropertyProven,
		BoundedRetention:    PropertyProven,
		ReclamationProgress: PropertyProven,
	}
}

func regionProperties() Properties {
	return Properties{
		LifetimeSafety:      PropertyProven,
		OwnershipClosure:    PropertyProven,
		BoundedRetention:    PropertyUnknown,
		ReclamationProgress: PropertyUnknown,
	}
}

func iterationProperties(conditional bool) Properties {
	safety := PropertyProven
	if conditional {
		safety = PropertyConditional
	}
	return Properties{
		LifetimeSafety:      safety,
		OwnershipClosure:    safety,
		BoundedRetention:    PropertyUnknown,
		ReclamationProgress: PropertyUnknown,
	}
}

func unknownProperties() Properties {
	return Properties{
		LifetimeSafety:      PropertyUnknown,
		OwnershipClosure:    PropertyUnknown,
		BoundedRetention:    PropertyUnknown,
		ReclamationProgress: PropertyUnknown,
	}
}

// Reason is one failed condition or blocker, with its witness.
type Reason struct {
	Code     string `json:"code"`
	Detail   string `json:"detail"`
	Position string `json:"position,omitempty"`
	Path     string `json:"path,omitempty"`
}

// ReleaseReport is the proposed reclamation point for a candidate.
type ReleaseReport struct {
	Function string `json:"function"`
	After    string `json:"after"` // SSA instruction rendering
	Kind     string `json:"kind"`  // access kind ("load_scalar", ...)
	Position string `json:"position,omitempty"`
}

// SiteReport is the per-allocation-site verdict.
type SiteReport struct {
	ID                  string         `json:"id"`
	Kind                string         `json:"kind"`
	Object              string         `json:"object"`
	Function            string         `json:"function"`
	Position            string         `json:"position,omitempty"`
	InLoop              bool           `json:"in_loop"`
	Decision            string         `json:"decision"`
	Strategy            string         `json:"strategy"`
	Verification        string         `json:"verification,omitempty"`
	VerificationDetail  string         `json:"verification_detail,omitempty"`
	Properties          Properties     `json:"properties"`
	RetentionRoot       string         `json:"retention_root,omitempty"`
	ProcessLifetimeRoot bool           `json:"process_lifetime_root,omitempty"`
	Path                []string       `json:"path,omitempty"`
	Release             *ReleaseReport `json:"release,omitempty"`
	// releaseAtScopeEnd records that every release point of a candidate is
	// the allocating function's own scope end, the only release the
	// independent model evaluates (modelcheck.go).
	releaseAtScopeEnd bool
	Releases          []ReleaseReport   `json:"releases,omitempty"` // all branch-exit release points
	Conditions        []check.Condition `json:"conditions"`
	Reasons           []Reason          `json:"reasons,omitempty"`
	PendingChecks     []string          `json:"pending_checks,omitempty"`
	// Iteration is the per-iteration lifetime verdict for loop buffers.
	Iteration  *iterlife.Verdict `json:"iteration,omitempty"`
	EscapePath string            `json:"escape_path,omitempty"`
	// ConditionalOn lists the explicit external contracts the decision
	// rests on (callee, argument, evidence class). Empty means none.
	ConditionalOn []string `json:"conditional_on,omitempty"`
	// Assurance states what the verdict rests on (basis, whether anything
	// independent checked it, outstanding obligations). It never authorises
	// reclamation.
	Assurance Assurance `json:"assurance"`
}

// Summary counts sites by decision.
type Summary struct {
	Sites      int `json:"sites"`
	Candidates int `json:"candidates"`
	Regions    int `json:"regions"`
	Iteration  int `json:"iteration_candidates,omitempty"`
	Unknown    int `json:"unknown"`
}

// Report is the top-level analyser output (stable JSON schema v1).
type Report struct {
	Tool          string             `json:"tool"`
	SchemaVersion int                `json:"schema_version"`
	Version       string             `json:"version"`
	Fingerprint   string             `json:"fingerprint"`
	Build         load.BuildInfo     `json:"build"`
	Sites         []SiteReport       `json:"sites"`
	Functions     []*effects.Summary `json:"functions,omitempty"`
	ModelCheck    *ModelCheckReport  `json:"model_check,omitempty"`
	Summary       Summary            `json:"summary"`
	// VerificationSummary counts sites by evidence basis, pending
	// obligations, trusted-assumption sites and unsupported model
	// translations.
	VerificationSummary VerificationSummary `json:"verification_summary"`
}

// Analyse runs the full pipeline over a loaded program: effect
// summaries to a fixed point, a deep provenance trace per allocation
// site, and independent checking of each candidate release. It builds
// a shared analysis context for the program and delegates to
// AnalyseWith; callers running several analyses over one load should
// build the context once and use AnalyseWith.
func Analyse(prog *load.Program, version string) *Report {
	return AnalyseWith(analysis.Build(prog), version)
}

// AnalyseWith is Analyse over an existing shared context. The model
// checker still runs here, independently of the context: the
// context supplies only structural facts (graph, summaries), never
// a verdict.
func AnalyseWith(ctx *analysis.Context, version string) *Report {
	prog := ctx.Prog
	g := ctx.Graph
	sums := ctx.Summaries
	rep := &Report{
		Tool:          "golife",
		SchemaVersion: 1,
		Version:       version,
		Fingerprint:   prog.Fingerprint,
		Build:         prog.Build,
		Sites:         []SiteReport{},
	}
	for _, site := range ctx.AllocSites() {
		rep.Sites = append(rep.Sites, analyseSite(g, site, sums))
	}
	for _, fn := range g.Functions {
		if s := sums[fn]; s != nil {
			rep.Functions = append(rep.Functions, s)
		}
	}
	sort.Slice(rep.Functions, func(i, j int) bool { return rep.Functions[i].Function < rep.Functions[j].Function })
	rep.ModelCheck = applyModelCheck(prog, rep.Sites)
	finishModelVerdict(rep.ModelCheck, len(rep.Sites))
	for i := range rep.Sites {
		rep.Sites[i].Assurance = assuranceOf(&rep.Sites[i])
	}
	rep.VerificationSummary = summariseVerification(rep.Sites)
	for _, s := range rep.Sites {
		rep.Summary.Sites++
		switch s.Decision {
		case DecisionCandidate:
			rep.Summary.Candidates++
		case DecisionRegionCandidate:
			rep.Summary.Regions++
		case DecisionIterationCandidate:
			rep.Summary.Iteration++
		default:
			rep.Summary.Unknown++
		}
	}
	return rep
}

func analyseSite(g *flow.Graph, site *flow.AllocSite, sums effects.Summaries) SiteReport {
	tr := g.TraceFrom(site, map[ssa.Value][]string{
		site.Value: {"alloc " + site.Object + " in " + site.Function.String()},
	}, flow.DeepMode)
	verdict := check.Check(g, site, tr, sums)

	sr := SiteReport{
		ID:         site.ID,
		Kind:       site.Kind,
		Object:     site.Object,
		Function:   site.Function.String(),
		Position:   site.Position,
		InLoop:     site.InLoop,
		Conditions: verdict.Conditions,
	}
	sr.RetentionRoot, sr.ProcessLifetimeRoot = retentionRoot(verdict)
	sr.ConditionalOn = contractUses(tr)
	if verdict.Candidate && verdict.Release != nil {
		sr.Decision = DecisionCandidate
		sr.Properties = candidateProperties()
		sr.Path = verdict.Path
		mk := func(rp check.ReleasePoint) ReleaseReport {
			kind := rp.Kind
			if kind == "" {
				for _, a := range tr.Accesses {
					if a.Instr == rp.Instr {
						kind = a.Kind
					}
				}
			}
			return ReleaseReport{
				Function: rp.Func.String(),
				After:    rp.Instr.String(),
				Kind:     kind,
				Position: g.Position(rp.Instr),
			}
		}
		primary := mk(*verdict.Release)
		sr.Release = &primary
		for _, rp := range verdict.Releases {
			sr.Releases = append(sr.Releases, mk(rp))
		}
		sr.releaseAtScopeEnd = releasesAtScopeEnd(site.Function, &verdict)
		sr.PendingChecks = append([]string{}, PendingChecks...)
		sr.Strategy = strategyFor(site, sr.Decision)
		return sr
	}

	if iv := iterlife.Analyse(g, site, sums); iv.Eligibility != iterlife.NotApplicable {
		sr.Iteration = iv
		if iv.Eligibility == iterlife.Static || iv.Eligibility == iterlife.Conditional {
			sr.Decision = DecisionIterationCandidate
			sr.Properties = iterationProperties(iv.Eligibility == iterlife.Conditional)
			sr.PendingChecks = append([]string{}, IterationPendingChecks...)
			sr.Strategy = strategyFor(site, sr.Decision)
			return sr
		}
	}

	if isRegionCandidate(site, verdict) {
		sr.Decision = DecisionRegionCandidate
		sr.Properties = regionProperties()
		sr.Path = verdict.Path
		sr.PendingChecks = append([]string{}, RegionPendingChecks...)
		for _, c := range verdict.Conditions {
			if !c.OK {
				sr.Reasons = append(sr.Reasons, Reason{Code: c.Code, Detail: c.Detail, Path: RenderPath(verdict.Path)})
			}
		}
		sr.EscapePath = RenderPath(verdict.Path)
		sr.Strategy = strategyFor(site, sr.Decision)
		return sr
	}

	sr.Decision = DecisionUnknown
	sr.Properties = unknownProperties()
	sr.Strategy = strategyFor(site, sr.Decision)
	seen := map[string]bool{}
	addReason := func(code, detail string, instr ssa.Instruction, path []string) {
		pos := ""
		if instr != nil {
			pos = g.Position(instr)
		}
		key := code + "@" + pos
		if seen[key] {
			return
		}
		seen[key] = true
		sr.Reasons = append(sr.Reasons, Reason{Code: code, Detail: detail, Position: pos, Path: flow.PathString(path)})
	}
	for _, c := range verdict.Conditions {
		if !c.OK {
			addReason(c.Code, c.Detail, nil, verdict.Path)
		}
	}
	for _, b := range verdict.Blockers {
		addReason(b.Code, b.Detail, b.Instr, b.Path)
	}
	if len(verdict.Blockers) > 0 {
		b := &verdict.Blockers[0]
		sr.EscapePath = flow.PathString(b.Path)
		sr.Path = b.Path
	} else if len(sr.Reasons) > 0 {
		sr.EscapePath = sr.Reasons[0].Path
		sr.Path = verdict.Path
	}
	if sr.Path == nil {
		sr.Path = verdict.Path
	}
	return sr
}

// retentionRoot identifies a known root retaining the allocation from
// the checker's effective blockers. Only a package-level variable (or a
// collection reached through one) is reported as a process-lifetime
// root; other escapes retain their descriptive root without that claim.
func retentionRoot(verdict check.Verdict) (string, bool) {
	fallback := ""
	for _, b := range verdict.Blockers {
		switch b.Code {
		case "store_escape":
			store, ok := b.Instr.(*ssa.Store)
			if !ok {
				continue
			}
			if global, ok := rootOfValue(store.Addr).(*ssa.Global); ok {
				return "package-level variable " + global.Name(), true
			}
			if fallback == "" {
				fallback = b.Detail
			}
		case "store_to_map":
			update, ok := b.Instr.(*ssa.MapUpdate)
			if !ok {
				continue
			}
			if global, ok := rootOfValue(update.Map).(*ssa.Global); ok {
				return "package-level map " + global.Name(), true
			}
			if fallback == "" {
				fallback = b.Detail
			}
		}
	}
	return fallback, false
}

// rootOfValue follows loads and transparent conversions to the value
// ultimately stored through or read.
func rootOfValue(v ssa.Value) ssa.Value {
	for v != nil {
		switch x := v.(type) {
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return v
			}
			v = x.X
		case *ssa.ChangeType:
			v = x.X
		case *ssa.ChangeInterface:
			v = x.X
		case *ssa.Convert:
			v = x.X
		default:
			return flow.RootOfAddr(v)
		}
	}
	return nil
}

// isRegionCandidate reports whether every proof condition holds
// except the loop-site and terminal-release conditions, which is the
// shape of a closed local cohort (e.g. a linked list built in a loop
// and consumed through its head): a region candidate, not yet a
// proved release.
func isRegionCandidate(site *flow.AllocSite, verdict check.Verdict) bool {
	if !site.InLoop {
		return false
	}
	if site.Kind != "make_slice" && site.Kind != "alloc" {
		return false
	}
	if len(verdict.Blockers) != 0 {
		return false
	}
	for _, c := range verdict.Conditions {
		if c.OK {
			continue
		}
		if c.Code == "not_in_loop" || c.Code == "terminal_release_point" {
			continue
		}
		return false
	}
	return true
}

// RenderPath joins a witness path for text output.
func RenderPath(path []string) string { return strings.Join(path, " -> ") }

// contractUses lists the contracts a trace relied on, once each.
func contractUses(tr *flow.Trace) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range tr.Contracts {
		k := fmt.Sprintf("%s arg%d [%s: %s]", c.Callee, c.ArgIndex, c.Evidence, c.Source)
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// releasesAtScopeEnd reports whether every release point of the verdict is
// in the allocating function and followed in its block only by the return
// (or by nothing but unconditional control flow to it). That is the only
// release the independent model evaluates: it proposes the release of every
// local object at the end of the allocating function, not at the analyser's
// release point (#92 VER-001).
func releasesAtScopeEnd(alloc *ssa.Function, v *check.Verdict) bool {
	rps := append([]check.ReleasePoint{}, v.Releases...)
	if v.Release != nil {
		rps = append(rps, *v.Release)
	}
	if len(rps) == 0 {
		return false
	}
	for _, rp := range rps {
		if rp.Func != alloc || rp.Instr == nil || rp.Instr.Block() == nil {
			return false
		}
		blk := rp.Instr.Block()
		seen := false
		for _, ins := range blk.Instrs {
			if ins == rp.Instr {
				seen = true
				continue
			}
			if !seen {
				continue
			}
			switch ins.(type) {
			case *ssa.Return, *ssa.DebugRef:
			default:
				return false
			}
		}
		if _, ok := blk.Instrs[len(blk.Instrs)-1].(*ssa.Return); !ok {
			return false
		}
	}
	return true
}
