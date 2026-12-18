// Package lifetime turns allocation sites into release obligations and
// release candidates: for each site it runs the provenance walk, asks
// the independent checker to validate a release point, and emits a
// stable, explainable report. Candidates are kept separate from
// checked proofs — in v1 every candidate still lists pending checks
// (panic-path cleanup, lowered pointer liveness), and any failed
// condition or blocker makes the site unknown with a witness path.
package lifetime

import (
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/check"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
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
)

// RegionPendingChecks lists what a region candidate has not proved.
var RegionPendingChecks = []string{"region_or_per_iteration_lifetime", "traversal_termination", "panic_cleanup", "lowered_pointer_liveness"}

// PendingChecks lists what a v1 candidate has not yet proved.
var PendingChecks = []string{"panic_cleanup", "lowered_pointer_liveness"}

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
	ID            string            `json:"id"`
	Kind          string            `json:"kind"`
	Object        string            `json:"object"`
	Function      string            `json:"function"`
	Position      string            `json:"position,omitempty"`
	InLoop        bool              `json:"in_loop"`
	Decision      string            `json:"decision"`
	Path          []string          `json:"path,omitempty"`
	Release       *ReleaseReport    `json:"release,omitempty"`
	Releases      []ReleaseReport   `json:"releases,omitempty"` // all branch-exit release points
	Conditions    []check.Condition `json:"conditions"`
	Reasons       []Reason          `json:"reasons,omitempty"`
	PendingChecks []string          `json:"pending_checks,omitempty"`
	EscapePath    string            `json:"escape_path,omitempty"`
}

// Summary counts sites by decision.
type Summary struct {
	Sites      int `json:"sites"`
	Candidates int `json:"candidates"`
	Regions    int `json:"regions"`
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
	Summary       Summary            `json:"summary"`
}

// Analyse runs the full pipeline over a loaded program: effect
// summaries to a fixed point, a deep provenance trace per allocation
// site, and independent checking of each candidate release.
func Analyse(prog *load.Program, version string) *Report {
	g := flow.Build(prog)
	sums := effects.ComputeAll(g)
	rep := &Report{
		Tool:          "golife",
		SchemaVersion: 1,
		Version:       version,
		Fingerprint:   prog.Fingerprint,
		Build:         prog.Build,
		Sites:         []SiteReport{},
	}
	for _, site := range g.AllocSites() {
		rep.Sites = append(rep.Sites, analyseSite(g, site, sums))
	}
	for _, fn := range g.Functions {
		if s := sums[fn]; s != nil {
			rep.Functions = append(rep.Functions, s)
		}
	}
	sort.Slice(rep.Functions, func(i, j int) bool { return rep.Functions[i].Function < rep.Functions[j].Function })
	for _, s := range rep.Sites {
		rep.Summary.Sites++
		switch s.Decision {
		case DecisionCandidate:
			rep.Summary.Candidates++
		case DecisionRegionCandidate:
			rep.Summary.Regions++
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
	if verdict.Candidate && verdict.Release != nil {
		sr.Decision = DecisionCandidate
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
		sr.PendingChecks = append([]string{}, PendingChecks...)
		return sr
	}

	if isRegionCandidate(site, verdict) {
		sr.Decision = DecisionRegionCandidate
		sr.Path = verdict.Path
		sr.PendingChecks = append([]string{}, RegionPendingChecks...)
		for _, c := range verdict.Conditions {
			if !c.OK {
				sr.Reasons = append(sr.Reasons, Reason{Code: c.Code, Detail: c.Detail, Path: RenderPath(verdict.Path)})
			}
		}
		sr.EscapePath = RenderPath(verdict.Path)
		return sr
	}

	sr.Decision = DecisionUnknown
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
