package main

import (
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
	"github.com/anicoll/alloy/internal/reuse"
	"github.com/anicoll/alloy/internal/slotgen"
	"github.com/anicoll/alloy/internal/textdiff"
)

// unifiedDiff renders a file's rewrite for people.
var unifiedDiff = textdiff.Unified

// previewSite is one candidate site in an alloy preview: the proposed
// rewrite (or the plan engine's decline reason), its exact site ID, any
// trusted assumption it relies on, and the analyser's own verdict.
type previewSite struct {
	// SiteID is the exact identifier of the site: the reclamation plan ID
	// when the plan engine authorised or declined it, otherwise the exact
	// allocation position.
	SiteID           string   `json:"site_id"`
	Position         string   `json:"position"`
	Function         string   `json:"function"`
	Var              string   `json:"var"`
	Kind             string   `json:"kind,omitempty"`
	Proposed         bool     `json:"proposed"`
	Reason           string   `json:"reason,omitempty"`
	Assumption       string   `json:"assumption,omitempty"`
	Conditional      bool     `json:"conditional"`
	PlanID           string   `json:"plan_id,omitempty"`
	Region           string   `json:"region,omitempty"`
	ClearElided      bool     `json:"clear_elided,omitempty"`
	RetainedFields   []string `json:"retained_fields,omitempty"`
	AnalyserDecision string   `json:"analyser_decision,omitempty"`
	AnalyserReasons  []string `json:"analyser_reasons,omitempty"`
}

// previewFile is one file whose proposed contents differ from disk.
type previewFile struct {
	Path            string `json:"path"`
	Diff            string `json:"diff"`
	SHA256Original  string `json:"sha256_original"`
	SHA256Rewritten string `json:"sha256_rewritten"`
}

// preview is the outcome of one analysis: a single load.Load, one
// shared analysis context and one lifetime report, feeding the
// plan-engine reuse transform exactly as `golife reuse -engine=plan`
// does. No new eligibility rules, no legacy engine.
type preview struct {
	Fingerprint string
	Build       load.BuildInfo
	Prog        *load.Program
	Sites       []previewSite
	Files       []previewFile
	Result      *reuse.Result
	// Shared static views retained for suggest/explain (#132), all
	// derived from the one load and one analysis context above.
	Ctx      *analysis.Context
	Lifetime *lifetime.Report
	Plans    *reclaim.Set
	HeapByID map[string]bool
	// Slots is the report behind -slots, nil without the flag.
	Slots *slotgen.Report
	// Escape holds the compiler diagnostics of the one -m run.
	Escape []coverage.EscapeDiagnostic
}

// slotSwitch says whether slot reuse is on, or is nil without -slots.
func (p *preview) slotSwitch() *slotgen.Switch {
	if p.Slots == nil {
		return nil
	}
	return p.Slots.Switch
}

// warn prints that slot reuse is off, or unsafe, if it was asked for.
func (p *preview) warn(cmd string, stderr *os.File) {
	if sw := p.slotSwitch(); sw != nil {
		fmt.Fprintf(stderr, "alloy %s: %s\n", cmd, sw)
	}
}

func (p *preview) summary() previewSummary {
	var s previewSummary
	for _, site := range p.Sites {
		if site.Proposed {
			s.Proposed++
			if site.Conditional {
				s.Conditional++
			}
		} else {
			s.Declined++
		}
	}
	s.Files = len(p.Files)
	return s
}

func buildPreview(f *optFlags, patterns []string) (*preview, error) {
	opts := load.Options{Patterns: patterns, Dir: f.Dir}
	if f.Tags != "" {
		opts.BuildFlags = []string{"-tags=" + f.Tags}
	}
	prog, err := load.Load(opts)
	if err != nil {
		return nil, err
	}

	// One shared context and one lifetime report for the whole
	// preview; plans and strategy analyses derive from them.
	// Conditional plans are only accepted when the operator explicitly
	// accepted that assumption class with -trust-*; the defaults accept
	// none.
	ctx := analysis.Build(prog)
	lifetimeRep := lifetime.AnalyseWith(ctx, toolVersion)
	plans := reclaim.BuildFrom(lifetimeRep, ctx, toolVersion)
	var accept []string
	if f.TrustIO {
		accept = append(accept, "io_no_retain")
	}
	if f.TrustDecoders {
		accept = append(accept, "decoder_no_retain")
	}
	base := reuse.Options{
		MaxRetain:         f.MaxRetain,
		TrustIOContract:   f.TrustIO,
		AcceptAssumptions: accept,
		Plans:             plans,
	}
	if f.Regions {
		base.Regions = region.AnalyseWith(ctx, toolVersion)
	}
	if f.Growth {
		base.Growth = true
		base.Appends = appendgen.AnalyseWith(ctx, toolVersion)
	}
	if f.Slots {
		base.Slots = slotgen.ForCommand(ctx, toolVersion)
	}
	if f.Typed {
		base.Typed = plans
	}
	// RT-003 containment, as in `golife reuse`: every pass declines an
	// allocation the stock compiler keeps off the heap rather than
	// turning it into retained heap storage. Fail closed if the escape
	// run itself fails.
	diags, err := coverage.CompilerEscape(prog)
	if err != nil {
		return nil, fmt.Errorf("compiler escape analysis: %w", err)
	}
	heap := coverage.HeapPositions(prog, diags)
	base.StackAllocated = func(from, to token.Position) bool {
		for _, h := range heap {
			if h.File != from.Filename || h.Line < from.Line || h.Line > to.Line {
				continue
			}
			if h.Line == from.Line && h.Col < from.Column || h.Line == to.Line && h.Col > to.Column {
				continue
			}
			return false
		}
		return true
	}

	res, err := reuse.Transform(prog.Packages, base)
	if err != nil {
		return nil, err
	}

	verdict := map[string]lifetime.SiteReport{}
	for _, s := range lifetimeRep.Sites {
		verdict[s.Position] = s
	}

	prev := &preview{
		Fingerprint: prog.Fingerprint,
		Build:       prog.Build,
		Prog:        prog,
		Result:      res,
		Ctx:         ctx,
		Lifetime:    lifetimeRep,
		Plans:       plans,
		HeapByID:    heapSites(ctx),
		Slots:       base.Slots,
		Escape:      diags,
	}
	for _, s := range res.Sites {
		ps := previewSite{
			SiteID:         s.PlanID,
			Position:       s.Position,
			Function:       s.Function,
			Var:            s.Var,
			Kind:           s.Kind,
			Proposed:       s.Transformed,
			Reason:         s.Reason,
			Assumption:     s.Assumption,
			PlanID:         s.PlanID,
			Region:         s.Region,
			ClearElided:    s.ClearElided,
			RetainedFields: s.RetainedFields,
		}
		if ps.SiteID == "" {
			ps.SiteID = s.Position
		}
		if s.Transformed && s.Assumption != "" {
			ps.Conditional = true
		}
		if v, ok := verdict[s.Position]; ok {
			ps.AnalyserDecision = v.Decision
			for _, r := range v.Reasons {
				ps.AnalyserReasons = append(ps.AnalyserReasons, r.Code)
			}
		}
		prev.Sites = append(prev.Sites, ps)
	}
	sort.SliceStable(prev.Sites, func(i, j int) bool {
		if prev.Sites[i].Position != prev.Sites[j].Position {
			return prev.Sites[i].Position < prev.Sites[j].Position
		}
		return prev.Sites[i].SiteID < prev.Sites[j].SiteID
	})

	paths := make([]string, 0, len(res.Files))
	for p := range res.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		orig, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		rewritten := res.Files[p]
		display := p
		if cwd, err := os.Getwd(); err == nil {
			if rel, err := filepath.Rel(cwd, p); err == nil && !strings.HasPrefix(rel, "..") {
				display = rel
			}
		}
		prev.Files = append(prev.Files, previewFile{
			Path:            p,
			Diff:            unifiedDiff(display, orig, rewritten),
			SHA256Original:  sha256Hex(orig),
			SHA256Rewritten: sha256Hex(rewritten),
		})
	}
	if prev.Sites == nil {
		prev.Sites = []previewSite{}
	}
	if prev.Files == nil {
		prev.Files = []previewFile{}
	}
	return prev, nil
}

// heapSites says for each allocation site whether it is one that can be on the
// heap (see coverage.isHeapSite).
func heapSites(ctx *analysis.Context) map[string]bool {
	heapByID := map[string]bool{}
	for _, s := range ctx.AllocSites() {
		switch v := s.Value.(type) {
		case *ssa.Alloc:
			heapByID[s.ID] = v.Heap
		case *ssa.MakeSlice, *ssa.MakeMap, *ssa.MakeChan:
			heapByID[s.ID] = true
		default:
			heapByID[s.ID] = false
		}
	}
	return heapByID
}
