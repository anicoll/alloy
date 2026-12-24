package main

import (
	"context"
	"fmt"
	"os"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/attribution"
	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/publish"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/reuse"
	"github.com/anicoll/alloy/internal/slotgen"
	"github.com/anicoll/alloy/internal/suggest"
)

// runSuggestExplain implements `alloy suggest` and `alloy explain`
// (issue #132). Both are read-only: they run the same single-load
// preview analysis as analyse/diff and rank or explain its heap sites.
// A profile contributes allocation cost only; it never grants
// eligibility or discharges an obligation (internal/suggest).
func runSuggestExplain(ctx context.Context, cmd string, args []string, stdout, stderr *os.File) int {
	_ = ctx
	f := newOptFlags()
	patterns, err := scanAlloyFlags(f, args)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 2
	}
	if f.Optimise {
		fmt.Fprintf(stderr, "alloy %s: -optimise is a build/test flag; suggest/explain are read-only and never apply changes\n", cmd)
		return 2
	}
	if f.Format != "text" && f.Format != "json" {
		fmt.Fprintf(stderr, "alloy %s: -format must be text or json, got %q\n", cmd, f.Format)
		return 2
	}
	switch f.Rank {
	case "", "bytes", "objects", "static":
	default:
		fmt.Fprintf(stderr, "alloy %s: -rank must be bytes, objects or static, got %q\n", cmd, f.Rank)
		return 2
	}
	if f.Rank != "" && f.Rank != "static" && f.Profile == "" {
		fmt.Fprintf(stderr, "alloy %s: -rank=%s requires -profile (no observed cost without one; omit -rank for the static report)\n", cmd, f.Rank)
		return 2
	}
	if cmd == "suggest" && f.Site != "" {
		fmt.Fprintf(stderr, "alloy suggest: -site is an explain flag (use `alloy explain -site=<id>`)\n")
		return 2
	}
	if cmd == "explain" && f.Top != 0 {
		fmt.Fprintf(stderr, "alloy explain: -top is a suggest flag\n")
		return 2
	}
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	// Explain selector: -site wins; otherwise the last argument after
	// the patterns is taken as the selector (documented in usage).
	selector := f.Site
	if cmd == "explain" && selector == "" && len(patterns) > 1 {
		selector = patterns[len(patterns)-1]
		patterns = patterns[:len(patterns)-1]
	}
	if cmd == "explain" && selector == "" {
		fmt.Fprintf(stderr, "alloy explain: requires -site=<exact site ID or position> (run `alloy suggest` to list IDs)\n")
		return 2
	}

	prev, err := buildPreview(f, patterns)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 1
	}

	prev.warn(cmd, stderr)

	in := suggestInput(f, prev, patterns)
	rep, err := suggest.Build(in)
	if err != nil {
		fmt.Fprintf(stderr, "alloy %s: %v\n", cmd, err)
		return 1
	}
	if sw := prev.slotSwitch(); sw != nil {
		rep.Notes = append(rep.Notes, sw.String())
	}

	rep.ModuleRoot = prev.Prog.ModuleRoot()

	if cmd == "explain" {
		out, err := suggest.Explain(rep, selector)
		if err != nil {
			fmt.Fprintf(stderr, "alloy explain: %v\n", err)
			return 2
		}
		if f.Format == "json" {
			if err := publish.JSON(stdout, out, rep.ModuleRoot); err != nil {
				fmt.Fprintf(stderr, "alloy explain: %v\n", err)
				return 1
			}
			return 0
		}
		suggest.WriteExplainText(stdout, out)
		return 0
	}
	if f.Format == "json" {
		if err := publish.JSON(stdout, rep, rep.ModuleRoot); err != nil {
			fmt.Fprintf(stderr, "alloy suggest: %v\n", err)
			return 1
		}
		return 0
	}
	suggest.WriteText(stdout, rep)
	return 0
}

// disabledSlots names strategy_disabled at the allocation of every value that a
// slot store would have reused. The backend reports a declined store at the
// store, where no suggestion is.
func disabledSlots(prev *preview, reuseByPos map[string]*reuse.Site) {
	if sw := prev.slotSwitch(); sw == nil || sw.State != slotgen.StateDisabled || prev.Result == nil {
		return
	}
	at := map[string]string{}
	for _, s := range prev.Slots.Sites {
		if s.Decision != nil {
			at[s.ID] = s.Decision.Allocation().Position()
		}
	}
	for _, s := range prev.Result.Sites {
		pos := at[s.PlanID]
		if s.Kind != "slot" || pos == "" {
			continue
		}
		if x := reuseByPos[pos]; x != nil {
			if x.Transformed {
				continue // another strategy rewrites the allocation
			}
			s.Reason = x.Reason + "; " + s.Reason
		}
		reuseByPos[pos] = &s
	}
}

// planIndex finds the reclamation plan of a site.
type planIndex struct{ byID, byPos map[string]*reclaim.Plan }

func indexPlans(set *reclaim.Set) planIndex {
	x := planIndex{map[string]*reclaim.Plan{}, map[string]*reclaim.Plan{}}
	for i := range set.Plans {
		p := &set.Plans[i]
		x.byID[p.AllocationID] = p
		x.byPos[p.Allocation.Position] = p
	}
	return x
}

func (x planIndex) of(s lifetime.SiteReport) *reclaim.Plan {
	if p := x.byID[s.ID]; p != nil {
		return p
	}
	return x.byPos[s.Position]
}

// suggestInput joins the preview's shared static views into the
// suggest engine's input. Eligibility evidence comes only from the
// lifetime report, the reclamation plans and the reuse transform that
// buildPreview already ran over the one load.
func suggestInput(f *optFlags, prev *preview, patterns []string) suggest.Input {
	// The report covers every function that the packages can run, also a method
	// that is only called through an interface. The rewrites do not.
	rewrites := indexPlans(prev.Plans)
	ctx, life, plans, heap := prev.Ctx, prev.Lifetime, rewrites, prev.HeapByID
	if wide := analysis.BuildForReport(prev.Prog); len(wide.Graph.Functions) != len(ctx.Graph.Functions) {
		ctx = wide
		life = lifetime.AnalyseWith(ctx, toolVersion)
		plans = indexPlans(reclaim.BuildFrom(life, ctx, toolVersion))
		heap = heapSites(ctx)
	}
	reuseByPos := map[string]*reuse.Site{}
	if prev.Result != nil {
		for i := range prev.Result.Sites {
			s := &prev.Result.Sites[i]
			reuseByPos[s.Position] = s
		}
	}
	disabledSlots(prev, reuseByPos)
	diffByFile := map[string]string{}
	for _, fl := range prev.Files {
		diffByFile[fl.Path] = fl.Diff
	}
	analysed := map[string]bool{}
	var sourceFiles []string
	for _, p := range prev.Prog.Packages {
		analysed[p.PkgPath] = true
		if p.Name == "main" {
			analysed["main"] = true
		}
		sourceFiles = append(sourceFiles, p.GoFiles...)
	}
	for _, pinfo := range prev.Prog.Build.Packages {
		analysed[pinfo.Path] = true
	}

	in := suggest.Input{
		Version: toolVersion, Fingerprint: prev.Fingerprint,
		Build: prev.Build, Patterns: patterns,
		DiffByFile:       diffByFile,
		ProfilePath:      f.Profile,
		RankBy:           f.Rank,
		Top:              f.Top,
		AnalysedPackages: analysed,
		SourceFiles:      sourceFiles,
	}
	rewritable := map[string]bool{}
	for _, s := range prev.Ctx.AllocSites() {
		rewritable[s.ID] = true
	}
	for _, s := range life.Sites {
		si := suggest.SiteInput{Site: s, Plan: plans.of(s), Rewrite: rewrites.of(s), Heap: heap[s.ID], Reuse: reuseByPos[s.Position]}
		if !rewritable[s.ID] && si.Reuse != nil && si.Reuse.Reason == reuse.NoPlan {
			si.Reuse = nil // true of the rewrites, and no news about the site
		}
		in.Sites = append(in.Sites, si)
	}
	implicit, _ := ctx.Graph.ImplicitSites()
	scratch, profileLine := map[string]bool{}, map[string]int{}
	for _, s := range ctx.AllocSites() {
		scratch[s.ID], profileLine[s.ID] = flow.AppendScratch(s), s.ProfileLine
	}
	var explicit []string
	for i, s := range in.Sites {
		in.Sites[i].ProfileLine = profileLine[s.Site.ID]
		if scratch[s.Site.ID] {
			in.Sites[i].NoCost = true
			continue
		}
		explicit = append(explicit, s.Site.Position)
	}
	for i, a := range coverage.ClassifyImplicit(prev.Prog, implicit, explicit, prev.Escape) {
		in.Implicit = append(in.Implicit, suggest.ImplicitInput{
			ID: a.ID, Class: a.Class, Function: a.Function, Position: a.Position, Escape: a.Escape,
			Main: implicit[i].Function.Pkg != nil && implicit[i].Function.Pkg.Pkg.Name() == "main",
		})
	}
	if f.Profile != "" {
		dir, err := resolveDir(f)
		if err != nil {
			in.ResolverWarning = err.Error()
		} else if r, err := attribution.LoadResolver(dir, patterns, f.buildFlags()); err != nil {
			// Dependencies then classify by path shape only; the
			// warning keeps that from reading as certain.
			in.ResolverWarning = fmt.Sprintf("module resolution failed (%v); dependency packages are classified by path shape only", err)
		} else {
			in.Resolver = r
		}
	}
	return in
}
