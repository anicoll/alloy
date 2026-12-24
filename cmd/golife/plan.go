package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/nativetransform"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
	"github.com/anicoll/alloy/internal/slotgen"
	"github.com/anicoll/alloy/pkg/nativeshadow"
)

// nativePlan selects where native instrumentation places logical releases.
type nativePlan struct {
	mode   string // "analyser": the analyser's proposed plan; "scope": scope exit and nil assignment only; "reclaim": reclamation plans (iteration-scoped buffer reuse)
	mutate string // seeded incorrect plan: "before" (analyser mode) or "early" (reclaim mode)
}

func (p nativePlan) valid() bool {
	if fault := p.analysisFault(); fault != "" {
		_, err := flow.ParseFault(fault)
		return err == nil && slices.Contains([]string{"analyser", "reclaim", "regions", "generations", "slots"}, p.mode)
	}
	if slices.Contains(nativeshadow.PlanFaults, p.mutate) || nativetransform.ReleaseAfterCall(p.mutate) > 0 {
		return p.mode == "analyser" || p.mode == "reclaim" || p.mode == "regions"
	}
	switch p.mode {
	case "analyser", "scope":
		return p.mutate == "" || p.mutate == "before"
	case "reclaim", "regions":
		return p.mutate == "" || p.mutate == "early" || p.mutate == "force"
	case "generations":
		return p.mutate == "" || p.mutate == "retire" || p.mutate == "retire-always"
	case "slots":
		return p.mutate == "" || p.mutate == "retire"
	}
	return false
}

// verifiable reports whether golife verify applies the plan. It builds a release
// plan in the mode analyser only; a seed of another mode would change nothing.
func (p nativePlan) verifiable() bool {
	return p.valid() && (p.mutate == "" || p.mode == "analyser" || p.mode == "scope")
}

// planMutations is the part of the -plan-mutate help that all commands share.
var planMutations = "for verification only, a plan that is wrong in another way while the program stays the same: '" + strings.Join(nativeshadow.PlanFaults, "', '") +
	"' or 'after-call-N' (right after the Nth of several calls that pass the variable to one function; also plans declined loop buffers) in the modes analyser, reclaim and regions; 'drop-alias=FILE.go:LINE' or 'drop-summary=FUNCTION' plans with an analysis that misses that alias, or believes that function (path/to/pkg.F, (*path/to/pkg.T).F, or F for every function of that name) keeps none of its arguments"

// analysisFault is the mutation as a fault of the analysis behind the plan
// (flow.ParseFault), or "".
func (p nativePlan) analysisFault() string {
	kind, arg, _ := strings.Cut(p.mutate, "=")
	switch kind {
	case "drop-alias", "drop-summary":
		return strings.ReplaceAll(kind, "-", "_") + "=" + arg
	}
	return ""
}

// forced reports whether the mutation also plans what the analysis declined.
func forced(mutate string) bool {
	return mutate == "force" || nativetransform.ReleaseAfterCall(mutate) > 0
}

// buildReleasePlan runs the analyser and returns its proposed releases for
// candidate sites. Sites with no proposed release, or no decision, are not in
// the plan: they stay on the scope-exit policy and are not counted as
// validating the analyser.
func buildReleasePlanWith(ctx *analysis.Context, version string) []nativetransform.PlannedRelease {
	rep := lifetime.AnalyseWith(ctx, version)
	var plan []nativetransform.PlannedRelease
	for _, s := range rep.Sites {
		if s.Decision != lifetime.DecisionCandidate {
			continue
		}
		file, line, ok := splitPos(s.Position)
		if !ok {
			continue
		}
		releases := s.Releases
		if len(releases) == 0 && s.Release != nil {
			releases = []lifetime.ReleaseReport{*s.Release}
		}
		type point struct {
			file string
			line int
		}
		seen := map[point]bool{}
		for _, r := range releases {
			rfile, rline, ok := splitPos(r.Position)
			if !ok || !sameDir(r.Position, s.Position) || seen[point{rfile, rline}] {
				continue
			}
			seen[point{rfile, rline}] = true
			plan = append(plan, nativetransform.PlannedRelease{
				File: file, AllocLine: line, AllocCol: posCol(s.Position), ReleaseFile: rfile, ReleaseLine: rline,
				AllocFunc: s.Function, ReleaseFunc: r.Function, Site: s.ID, Rule: ruleOf(s),
			})
		}
	}
	return plan
}

// buildAppendPlan turns the append analysis into the generation plan the
// native run validates: each site's class and whether the replaced
// generation may be retired. mutate seeds an incorrect plan: "retire" claims
// every replacing append's previous generation dead, ignoring the analysis;
// "retire-always" also retires after in-place appends, unconditionally.
// Lines holding more than one append are left unplanned (observed only).
func buildAppendPlanWith(ctx *analysis.Context, mutate string) []nativetransform.PlannedAppend {
	rep := appendgen.AnalyseWith(ctx, toolVersion)
	perLine := map[string]int{}
	type key struct {
		file string
		line int
	}
	keyOf := func(pos string) (key, bool) {
		file, line, ok := splitPos(pos)
		return key{file, line}, ok
	}
	for _, s := range rep.Sites {
		if k, ok := keyOf(s.Position); ok {
			perLine[fmt.Sprintf("%s:%d", k.file, k.line)]++
		}
	}
	var plan []nativetransform.PlannedAppend
	for _, s := range rep.Sites {
		k, ok := keyOf(s.Position)
		if !ok || perLine[fmt.Sprintf("%s:%d", k.file, k.line)] != 1 {
			continue
		}
		p := nativetransform.PlannedAppend{File: k.file, Line: k.line, Col: posCol(s.Position)}
		switch s.Class {
		case appendgen.AppendInPlace:
			p.Class = nativeshadow.ExpectInPlace
		case appendgen.AppendReplaces:
			p.Class = nativeshadow.ExpectReplaces
		}
		for _, e := range s.Eligible {
			if e == appendgen.GenerationRetirement {
				p.RetirePrevious = true
			}
		}
		switch mutate {
		case "retire":
			p.RetirePrevious = s.Class != appendgen.AppendInPlace
		case "retire-always":
			p.RetirePrevious, p.Unconditional = true, true
		}
		plan = append(plan, p)
	}
	return plan
}

// buildSlotPlan turns the slot analysis into the plan the native run
// validates: each store's root and whether the replaced value may be
// retired (only when the analysis found the store eligible), the statements
// that read a slot into a variable, and the functions that return slot
// content. mutate "retire" seeds an incorrect plan that claims every
// replaced value dead whatever the analysis found.
func buildSlotPlanWith(ctx *analysis.Context, mutate string) ([]nativetransform.PlannedSlot, []nativetransform.PlannedSlotRead, []string) {
	rep := slotgen.AnalyseWith(ctx, toolVersion)
	perLine := map[string]int{}
	for _, s := range rep.Sites {
		if file, line, ok := splitPos(s.Position); ok {
			perLine[fmt.Sprintf("%s:%d", file, line)]++
		}
	}
	var slots []nativetransform.PlannedSlot
	for _, s := range rep.Sites {
		file, line, ok := splitPos(s.Position)
		if !ok || (s.Op != "replace" && s.Op != "evict") || perLine[fmt.Sprintf("%s:%d", file, line)] != 1 {
			continue
		}
		retire := len(s.Eligible) > 0 || (mutate == "retire" && s.Op == "replace")
		slots = append(slots, nativetransform.PlannedSlot{File: file, Line: line, Col: posCol(s.Position), Root: s.Root, RetirePrevious: retire})
	}
	var reads []nativetransform.PlannedSlotRead
	getters := map[string]bool{}
	for _, r := range rep.Roots {
		for _, rd := range r.Readers {
			if file, line, ok := splitPos(rd.Position); ok {
				reads = append(reads, nativetransform.PlannedSlotRead{File: file, Line: line, Root: r.ID})
			}
			if rd.Kind == slotgen.ReturnedAlias || rd.Kind == slotgen.Retained {
				name := rd.Function[strings.LastIndex(rd.Function, ".")+1:]
				getters[name] = true
			}
		}
	}
	var names []string
	for n := range getters {
		names = append(names, n)
	}
	sort.Strings(names)
	return slots, reads, names
}

// splitPos parses a "file:line:col" position into (base file, line).
// A position without a column is not a full identity and fails closed.
func splitPos(pos string) (string, int, bool) {
	id, ok := allocid.ParsePositionString(pos)
	if !ok || id.Column == 0 {
		return "", 0, false
	}
	return filepath.Base(id.File), id.Line, true
}

// sameDir reports whether two positions lie in one directory, and so in one
// package.
func sameDir(a, b string) bool {
	fa, _, oka := splitPosFull(a)
	fb, _, okb := splitPosFull(b)
	return oka && okb && filepath.Dir(fa) == filepath.Dir(fb)
}

// ruleOf names the candidate rule: the strategy and the analyser conditions
// that held for the site.
func ruleOf(s lifetime.SiteReport) string {
	var ok []string
	for _, c := range s.Conditions {
		if c.OK {
			ok = append(ok, c.Code)
		}
	}
	return s.Strategy + " [" + strings.Join(ok, ", ") + "]"
}

// planSiteStatus is the native verifier's verdict on one reclamation plan.
// observed_clean means the executed paths showed no violation; it is not a
// proof and never promotes a static obligation.
type planSiteStatus struct {
	AllocationID string `json:"allocation_id"`
	Position     string `json:"position"`
	// SourceSHA256 fingerprints the package source that ran, so that a
	// module-relative AllocationID is not joined to other source.
	SourceSHA256 string   `json:"source_sha256,omitempty"`
	Static       string   `json:"static"`
	Assumptions  []string `json:"assumptions,omitempty"`
	ReleaseLine  int      `json:"release_line,omitempty"`
	Seeded       string   `json:"seeded_mutation,omitempty"`
	Allocations  int      `json:"allocations_observed"`
	Generations  int      `json:"generations_observed"`
	Violations   int      `json:"violations"`
	Native       string   `json:"native"` // not_executed, observed_clean, violated, unvalidated, not_instrumented
	Reason       string   `json:"reason,omitempty"`

	file string
	line int
}

// buildReclaimReleasePlan turns buffer-reuse plans into native releases: the
// logical object of each iteration ends at the end of the loop body (or, for
// a seeded invalid plan with mutate "early", right after the statement
// following the allocation). Plans whose body shape cannot be mapped are
// reported as not instrumented rather than guessed.
func buildReclaimReleasePlanWith(ctx *analysis.Context, mutate string) ([]nativetransform.PlannedRelease, []planSiteStatus, *reclaim.Set) {
	set := reclaim.BuildWith(ctx, toolVersion)
	var rel []nativetransform.PlannedRelease
	var sites []planSiteStatus
	for _, p := range set.Plans {
		reuse := p.Strategy == reclaim.BufferReuse || p.Strategy == reclaim.TypedReuse
		against := forced(mutate) && !reuse && p.Lifetime.Loop != nil
		if !reuse && !against {
			continue
		}
		fullFile, line, ok := splitPosFull(p.Allocation.Position)
		st := planSiteStatus{AllocationID: p.AllocationID, Position: p.Allocation.Position, Static: p.Verification.Static, Seeded: mutate, Native: "not_instrumented"}
		for _, a := range p.Assumptions {
			st.Assumptions = append(st.Assumptions, a.Code)
		}
		if !ok {
			st.Reason = "allocation position unavailable"
			sites = append(sites, st)
			continue
		}
		st.file, st.line = filepath.Base(fullFile), line
		rl, atEnd, why := iterationReleaseLine(fullFile, line, mutate == "early")
		if rl == 0 {
			st.Reason = why
			sites = append(sites, st)
			continue
		}
		st.ReleaseLine = rl
		rule := "buffer_reuse [iteration plan, " + p.Verification.Static + "]"
		if p.Strategy == reclaim.TypedReuse {
			rule = "typed_reuse [iteration plan, " + p.Verification.Static + "]"
		}
		if against {
			rule = "buffer_reuse [seeded: forced against the analyser verdict, " + p.Verification.Static + "]"
		}
		rel = append(rel, nativetransform.PlannedRelease{
			File: st.file, AllocLine: line, AllocCol: posCol(p.Allocation.Position), ReleaseLine: rl,
			AllocFunc: p.Allocation.Function, ReleaseFunc: p.Allocation.Function, Site: p.AllocationID, Rule: rule, AtBlockEnd: atEnd,
		})
		st.Native = "not_executed"
		sites = append(sites, st)
	}
	return rel, sites, set
}

// buildRegionReleasePlan verifies region plans natively: every member of an
// eligible iteration cohort is allocated and released at the iteration
// boundary under one region identity, so the trace carries region events and
// generations. Seeded mutations: "early" releases members before their last
// use; "force" also plans loop buffers the analysis declined, grouping them
// by loop, to show that an incorrect region plan is caught.
func buildRegionReleasePlanWith(ctx *analysis.Context, mutate string) ([]nativetransform.PlannedRelease, []planSiteStatus) {
	regions := region.AnalyseWith(ctx, toolVersion)
	cohortOf := map[string]string{}
	for _, p := range regions.Regions {
		if p.Kind != region.KindCohort || p.Properties.Eligibility != region.Eligible {
			continue
		}
		for _, m := range p.Members {
			cohortOf[m.Position] = p.ID
		}
	}
	rel, sites, set := buildReclaimReleasePlanWith(ctx, mutate)
	loopOf := map[string]string{}
	posOf := map[string]string{}
	for _, p := range set.Plans {
		posOf[p.AllocationID] = p.Allocation.Position
		if p.Lifetime.Loop != nil {
			loopOf[p.AllocationID] = p.Allocation.Function + "#loop@" + p.Lifetime.Loop.Header
		}
	}
	var outRel []nativetransform.PlannedRelease
	keep := map[string]bool{}
	for _, r := range rel {
		pos := posOf[r.Site]
		id := cohortOf[pos]
		if id == "" && forced(mutate) {
			id = loopOf[r.Site]
		}
		if id == "" {
			continue
		}
		r.Region = id
		r.Rule = "region_reuse [" + id + "]"
		outRel = append(outRel, r)
		keep[r.Site] = true
	}
	var outSites []planSiteStatus
	for _, s := range sites {
		if keep[s.AllocationID] {
			outSites = append(outSites, s)
		}
	}
	return outRel, outSites
}

// splitPosFull parses a "file:line:col" position into (path, line).
// posCol returns the column of a file:line:col position, or 0.
func posCol(pos string) int {
	id, ok := allocid.ParsePositionString(pos)
	if !ok {
		return 0
	}
	return id.Column
}

func splitPosFull(pos string) (string, int, bool) {
	id, ok := allocid.ParsePositionString(pos)
	if !ok || id.Column == 0 {
		return "", 0, false
	}
	return id.File, id.Line, true
}

// iterationReleaseLine finds the line after whose statement the iteration's
// object may be released: the last statement of the loop body containing the
// allocation, or (early) the statement right after the allocation's.
func iterationReleaseLine(path string, allocLine int, early bool) (int, bool, string) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return 0, false, "cannot parse source: " + err.Error()
	}
	var body *ast.BlockStmt
	ast.Inspect(f, func(n ast.Node) bool {
		var b *ast.BlockStmt
		switch l := n.(type) {
		case *ast.ForStmt:
			b = l.Body
		case *ast.RangeStmt:
			b = l.Body
		default:
			return true
		}
		if fset.Position(b.Lbrace).Line <= allocLine && allocLine <= fset.Position(b.Rbrace).Line {
			body = b // innermost wins: visited after enclosing loops
		}
		return true
	})
	if body == nil {
		return 0, false, "allocation is not directly inside a loop body"
	}
	idx := -1
	for i, st := range body.List {
		if fset.Position(st.Pos()).Line <= allocLine && allocLine <= fset.Position(st.End()).Line {
			idx = i
		}
	}
	if idx < 0 {
		return 0, false, "allocation statement not found in the loop body"
	}
	simple := func(st ast.Stmt) bool {
		switch st.(type) {
		case *ast.ExprStmt, *ast.AssignStmt, *ast.IncDecStmt, *ast.DeclStmt, *ast.SendStmt:
			return true
		}
		return false
	}
	last := len(body.List) - 1
	if early {
		if idx+1 >= last || !simple(body.List[idx+1]) {
			return 0, false, "no later statement to release before (seeded early release would not be wrong)"
		}
		return fset.Position(body.List[idx+1].End()).Line, false, ""
	}
	if !simple(body.List[last]) {
		// A compound final statement (if, switch, nested loop): release at the
		// end of the body, which every path that finishes the iteration reaches.
		return fset.Position(body.Rbrace).Line, true, ""
	}
	return fset.Position(body.List[last].End()).Line, false, ""
}

// stampSources records on each plan site the source hash of its package.
func stampSources(ctx *analysis.Context, sites []planSiteStatus) []planSiteStatus {
	pkgOf := map[string]string{}
	for _, s := range ctx.AllocSites() {
		pkgOf[s.ID] = s.Key.Package
	}
	hashes := map[string]string{}
	for i := range sites {
		pkg := pkgOf[sites[i].AllocationID]
		if _, ok := hashes[pkg]; !ok {
			hashes[pkg] = ctx.Prog.SourceHash(pkg)
		}
		sites[i].SourceSHA256 = hashes[pkg]
	}
	return sites
}
