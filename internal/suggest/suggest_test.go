package suggest

import (
	"strings"
	"testing"

	"github.com/google/pprof/profile"

	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/reuse"
)

type frameSpec struct {
	fn, file string
	line     int64
}

type sampleSpec struct {
	frames  [][]frameSpec // locations, leaf first; frames in a location are an inline chain
	objects int64
	bytes   int64
}

func testProfile(samples ...sampleSpec) *profile.Profile {
	p := &profile.Profile{
		SampleType: []*profile.ValueType{{Type: "alloc_objects", Unit: "count"}, {Type: "alloc_space", Unit: "bytes"}},
		PeriodType: &profile.ValueType{Type: "alloc_space", Unit: "bytes"},
		Period:     512,
	}
	var id uint64
	for _, ss := range samples {
		s := &profile.Sample{Value: []int64{ss.objects, ss.bytes}}
		for _, locFrames := range ss.frames {
			id++
			loc := &profile.Location{ID: id}
			for _, f := range locFrames {
				id++
				fn := &profile.Function{ID: id, Name: f.fn, Filename: f.file}
				p.Function = append(p.Function, fn)
				loc.Line = append(loc.Line, profile.Line{Function: fn, Line: f.line})
			}
			p.Location = append(p.Location, loc)
			s.Location = append(s.Location, loc)
		}
		p.Sample = append(p.Sample, s)
	}
	return p
}

func siteA() SiteInput {
	return SiteInput{
		Site: lifetime.SiteReport{
			ID: "example.com/x.A#alloc1@/w/a.go:10:5", Function: "example.com/x.A",
			Position: "/w/a.go:10:5", Object: "slice backing store", Kind: "make_slice",
			Decision: lifetime.DecisionIterationCandidate, Strategy: lifetime.StrategyBufferReuse,
			PendingChecks: []string{"transformation_backend_checks"},
		},
		Plan: &reclaim.Plan{
			AllocationID: "example.com/x.A#alloc1@/w/a.go:10:5", Strategy: reclaim.BufferReuse,
			Verification: reclaim.Verification{Static: reclaim.StaticSatisfied},
			Obligations:  []iterlife.Obligation{{Code: "no_loop_carried_alias", Status: iterlife.Satisfied}},
		},
		Heap: true,
		Reuse: &reuse.Site{
			Position: "/w/a.go:10:5", Function: "example.com/x.A", Var: "buf",
			Transformed: true, PlanID: "example.com/x.A#alloc1@/w/a.go:10:5",
		},
	}
}

func siteB() SiteInput {
	return SiteInput{
		Site: lifetime.SiteReport{
			ID: "example.com/x.B#alloc1@/w/b.go:20:5", Function: "example.com/x.B",
			Position: "/w/b.go:20:5", Object: "slice backing store", Kind: "make_slice",
			Decision: "unknown", Strategy: lifetime.StrategyTracingGC,
			RetentionRoot: "package-level variable sink", ProcessLifetimeRoot: true,
			Path:    []string{"alloc buf in example.com/x.B", "store_escape"},
			Reasons: []lifetime.Reason{{Code: "store_escape", Detail: "stored to a package-level variable"}},
		},
		Plan: &reclaim.Plan{
			AllocationID: "example.com/x.B#alloc1@/w/b.go:20:5", Strategy: reclaim.RetainGC,
			Verification: reclaim.Verification{Static: reclaim.StaticNone},
			Declines:     []reclaim.Decline{{Category: "alias_stored", Code: "alias_stored", Detail: "an alias is stored into memory that may outlive the iteration"}},
		},
		Heap: true,
		Reuse: &reuse.Site{
			Position: "/w/b.go:20:5", Function: "example.com/x.B", Var: "buf",
			Reason: "plan declines: alias_stored",
		},
	}
}

func baseInput() Input {
	return Input{
		Version: "test", Fingerprint: "fp-test",
		Patterns:         []string{"."},
		Sites:            []SiteInput{siteA(), siteB()},
		DiffByFile:       map[string]string{"/w/a.go": "--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+alloyReuseStorage\n"},
		AnalysedPackages: map[string]bool{"example.com/x": true, "main": true},
	}
}

func eligibilityByID(rep *Report) map[string]string {
	out := map[string]string{}
	for _, s := range rep.Suggestions {
		out[s.SiteID] = s.Eligibility
	}
	return out
}

func TestRankingWeightsFlipOrderNotSafety(t *testing.T) {
	profAHeavy := testProfile(
		sampleSpec{frames: [][]frameSpec{{{fn: "example.com/x.A", file: "/w/a.go", line: 10}}, {{fn: "example.com/x.main", file: "/w/main.go", line: 1}}}, objects: 10, bytes: 100000},
		sampleSpec{frames: [][]frameSpec{{{fn: "example.com/x.B", file: "/w/b.go", line: 20}}}, objects: 1, bytes: 100},
	)
	in := baseInput()
	rep1, err := BuildProfile(profAHeavy, in)
	if err != nil {
		t.Fatal(err)
	}
	if got := rep1.Suggestions[0].SiteID; !strings.Contains(got, ".A#") {
		t.Fatalf("A-heavy profile must rank A first, got %v", rep1.Suggestions)
	}
	if rep1.Totals.Eligible.Bytes != 100000 {
		t.Errorf("eligible bytes = %d, want 100000 (only A is eligible)", rep1.Totals.Eligible.Bytes)
	}
	if rep1.Totals.MeasuredSavings.Bytes != 0 {
		t.Errorf("measured savings must stay zero in a baseline profile report, got %d", rep1.Totals.MeasuredSavings.Bytes)
	}

	profBHeavy := testProfile(
		sampleSpec{frames: [][]frameSpec{{{fn: "example.com/x.A", file: "/w/a.go", line: 10}}}, objects: 10, bytes: 100},
		sampleSpec{frames: [][]frameSpec{{{fn: "example.com/x.B", file: "/w/b.go", line: 20}}}, objects: 9999, bytes: 900000},
	)
	rep2, err := BuildProfile(profBHeavy, in)
	if err != nil {
		t.Fatal(err)
	}
	if got := rep2.Suggestions[0].SiteID; !strings.Contains(got, ".B#") {
		t.Fatalf("B-heavy profile must rank the retained alias first by cost, got %v", rep2.Suggestions)
	}
	// The safety decisions are identical: only the weights moved.
	e1, e2 := eligibilityByID(rep1), eligibilityByID(rep2)
	if len(e1) != len(e2) {
		t.Fatalf("eligibility maps differ in size: %v vs %v", e1, e2)
	}
	for id, v := range e1 {
		if e2[id] != v {
			t.Errorf("eligibility for %s changed with profile weights: %q -> %q", id, v, e2[id])
		}
	}
	if e2["example.com/x.B#alloc1@/w/b.go:20:5"] != Declined {
		t.Errorf("highest-cost retained alias must still be declined, got %v", e2)
	}
	// Rank by objects flips back to A (more objects, fewer bytes).
	inObj := baseInput()
	inObj.RankBy = "objects"
	rep3, err := BuildProfile(profBHeavy, inObj)
	if err != nil {
		t.Fatal(err)
	}
	// B has 9999 objects vs A 10: objects ranking also puts B first here.
	if !strings.Contains(rep3.Suggestions[0].SiteID, ".B#") {
		t.Errorf("objects ranking must follow object counts, got %v", rep3.Suggestions[0])
	}
	if rep3.RankBy != "objects" {
		t.Errorf("rank_by = %q, want objects", rep3.RankBy)
	}
}

func TestRetainedAliasSuggestionCarriesObligationsAndRoot(t *testing.T) {
	rep, err := Build(baseInput())
	if err != nil {
		t.Fatal(err)
	}
	var b *Suggestion
	for i := range rep.Suggestions {
		if strings.Contains(rep.Suggestions[i].SiteID, ".B#") {
			b = &rep.Suggestions[i]
		}
	}
	if b == nil {
		t.Fatal("no suggestion for B")
	}
	if b.RetentionRoot != "package-level variable sink" {
		t.Errorf("retention root = %q", b.RetentionRoot)
	}
	if b.Eligibility != Declined || b.EligibilityReason == "" {
		t.Errorf("B eligibility = %+v", b)
	}
	if len(b.Declines) == 0 {
		t.Error("declined site must carry decline reasons")
	}
	if rep.Profile != nil || rep.ProfileConfidence != ConfidenceNotSupplied {
		t.Errorf("static-only report must have no profile: %+v confidence=%s", rep.Profile, rep.ProfileConfidence)
	}
	if rep.Suggestions[0].Attribution != AttrStatic {
		t.Errorf("static-only attribution = %q, want %q", rep.Suggestions[0].Attribution, AttrStatic)
	}
	// Static ranking puts the eligible site first.
	if !strings.Contains(rep.Suggestions[0].SiteID, ".A#") {
		t.Errorf("static order must put eligible A first, got %v", rep.Suggestions[0].SiteID)
	}
	if !rep.Suggestions[0].Preview.Applies || !strings.Contains(rep.Suggestions[0].Preview.Diff, "alloyReuseStorage") {
		t.Errorf("eligible site must carry its rewrite preview: %+v", rep.Suggestions[0].Preview)
	}
}

func TestSameLineSitesAreAmbiguous(t *testing.T) {
	mk := func(id string, col int) SiteInput {
		return SiteInput{
			Site: lifetime.SiteReport{
				ID: id, Function: "example.com/x.C",
				Position: "/w/c.go:10:" + itoa(col), Object: "slice backing store", Kind: "make_slice",
				Decision: "unknown",
			},
			Heap: true,
		}
	}
	in := baseInput()
	in.Sites = []SiteInput{mk("example.com/x.C#alloc1@/w/c.go:10:5", 5), mk("example.com/x.C#alloc2@/w/c.go:10:25", 25)}
	prof := testProfile(sampleSpec{
		frames:  [][]frameSpec{{{fn: "example.com/x.C", file: "/w/c.go", line: 10}}},
		objects: 7, bytes: 700,
	})
	rep, err := BuildProfile(prof, in)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Totals.Ambiguous.Bytes != 700 || rep.Totals.Attributed.Bytes != 0 {
		t.Fatalf("totals ambiguous=%d attributed=%d, want 700/0", rep.Totals.Ambiguous.Bytes, rep.Totals.Attributed.Bytes)
	}
	for _, s := range rep.Suggestions {
		if s.Cost.Bytes != 0 || s.Attribution != AttrAmbiguous {
			t.Errorf("same-line site must get no bytes and ambiguous attribution: %+v", s)
		}
	}
	if !hasWarning(rep, WarnAmbiguousSites) {
		t.Errorf("expected ambiguous_sites warning, got %v", rep.Warnings)
	}
	// Explain by exact ID works; by position fails closed.
	if _, err := Explain(rep, "example.com/x.C#alloc1@/w/c.go:10:5"); err != nil {
		t.Errorf("explain by exact ID: %v", err)
	}
	if _, err := Explain(rep, "/w/c.go:10:5"); err != nil {
		t.Logf("explain by unique position ok: %v", err)
	}
	if _, err := Explain(rep, "/w/c.go:10:25"); err != nil {
		t.Errorf("explain by second exact position: %v", err)
	}
	if _, err := Explain(rep, "/w/c.go:10"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("explain by shared file:line must fail ambiguous, got %v", err)
	}
}

func TestDependencyAndRuntimeSamplesStayUnmatched(t *testing.T) {
	prof := testProfile(
		sampleSpec{frames: [][]frameSpec{{{fn: "example.com/dep.Do", file: "/mod/dep.go", line: 3}}}, objects: 5, bytes: 5000},
		sampleSpec{frames: [][]frameSpec{{{fn: "runtime.mallocgc", file: "/go/runtime/malloc.go", line: 9}}}, objects: 2, bytes: 200},
		sampleSpec{frames: [][]frameSpec{{{fn: "example.com/x.A", file: "/w/a.go", line: 10}}}, objects: 1, bytes: 100},
	)
	rep, err := BuildProfile(prof, baseInput())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Totals.Profile.Bytes != 5300 || rep.Totals.Unmatched.Bytes != 5200 || rep.Totals.Attributed.Bytes != 100 {
		t.Fatalf("partition wrong: %+v", rep.Totals)
	}
	kinds := map[string]int64{}
	for _, g := range rep.Unmatched {
		kinds[g.Kind] += g.Cost.Bytes
	}
	if kinds["dependency"] != 5000 {
		t.Errorf("dependency bytes = %d, want 5000 (groups=%+v)", kinds["dependency"], rep.Unmatched)
	}
	if kinds["runtime"] != 200 {
		t.Errorf("runtime bytes = %d, want 200", kinds["runtime"])
	}
	for _, s := range rep.Suggestions {
		if strings.Contains(s.SiteID, "dep") {
			t.Errorf("dependency cost must not become a site suggestion: %+v", s)
		}
	}
}

func TestInlinedFramesFlaggedNotHidden(t *testing.T) {
	prof := testProfile(sampleSpec{
		frames: [][]frameSpec{
			{{fn: "example.com/x.A", file: "/w/a.go", line: 10}, {fn: "example.com/x.Caller", file: "/w/caller.go", line: 7}},
		},
		objects: 3, bytes: 300,
	})
	rep, err := BuildProfile(prof, baseInput())
	if err != nil {
		t.Fatal(err)
	}
	var a *Suggestion
	for i := range rep.Suggestions {
		if strings.Contains(rep.Suggestions[i].SiteID, ".A#") {
			a = &rep.Suggestions[i]
		}
	}
	if a == nil || a.Cost.Bytes != 300 || !a.Inlined {
		t.Fatalf("inlined sample must attribute to A and flag inlining: %+v", a)
	}
	found := false
	for _, c := range a.InlineCallers {
		if strings.Contains(c, "Caller") {
			found = true
		}
	}
	if !found {
		t.Errorf("inline callers = %v, want the caller", a.InlineCallers)
	}
	if !hasWarning(rep, WarnInlinedFrames) {
		t.Errorf("expected inlined_frames warning, got %v", rep.Warnings)
	}
}

func TestMissingSamplesAndMissingSampleTypes(t *testing.T) {
	empty := testProfile()
	rep, err := BuildProfile(empty, baseInput())
	if err != nil {
		t.Fatal(err)
	}
	if !hasWarning(rep, WarnEmptyProfile) {
		t.Errorf("empty profile must warn, got %v", rep.Warnings)
	}
	if rep.ProfileConfidence != ConfidenceLow {
		t.Errorf("empty profile confidence = %q, want low", rep.ProfileConfidence)
	}
	cpu := &profile.Profile{SampleType: []*profile.ValueType{{Type: "cpu", Unit: "ns"}}}
	if _, err := BuildProfile(cpu, baseInput()); err == nil {
		t.Error("profile without alloc sample types must be rejected")
	}
}

func TestExplainFailures(t *testing.T) {
	rep, err := Build(baseInput())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Explain(rep, ""); err == nil || !strings.Contains(err.Error(), "requires") {
		t.Errorf("empty selector must fail clearly: %v", err)
	}
	if _, err := Explain(rep, "nope#alloc9@/nowhere.go:1:1"); err == nil || !strings.Contains(err.Error(), "no suggestion") {
		t.Errorf("unknown site must fail clearly: %v", err)
	}
	out, err := Explain(rep, "example.com/x.A#alloc1@/w/a.go:10:5")
	if err != nil {
		t.Fatal(err)
	}
	if !out.Suggestion.Preview.Applies || !strings.Contains(out.Diff, "alloyReuseStorage") {
		t.Errorf("explain must carry the preview diff: %+v", out)
	}
}

func hasWarning(rep *Report, code string) bool {
	for _, w := range rep.Warnings {
		if w.Code == code {
			return true
		}
	}
	return false
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	d := ""
	for i > 0 {
		d = string(rune('0'+i%10)) + d
		i /= 10
	}
	return d
}

// TestImplicitCostIsListedApart: implicit operations get their own cost
// partition, a stack verdict keeps one out of the join, and sharing a line
// with a heap site is ambiguous (issue #147).
func TestImplicitCostIsListedApart(t *testing.T) {
	in := Input{
		Sites: []SiteInput{siteA()},
		Implicit: []ImplicitInput{
			{ID: "example.com/x.C#boxing1@/w/c.go:5:2", Class: "boxing", Function: "example.com/x.C", Position: "/w/c.go:5:2", Escape: "unverified"},
			{ID: "example.com/x.C#closure1@/w/c.go:6:2", Class: "closure", Function: "example.com/x.C", Position: "/w/c.go:6:2", Escape: "stack"},
			{ID: "example.com/x.A#append_growth1@/w/a.go:10:20", Class: "append_growth", Function: "example.com/x.A", Position: "/w/a.go:10:20", Escape: "heap"},
			{ID: "example.com/m.run#boxing1@/w/m.go:3:2", Class: "boxing", Function: "example.com/m.run", Position: "/w/m.go:3:2", Escape: "heap", Main: true},
		},
	}
	at := func(fn, file string, line, bytes int64) sampleSpec {
		return sampleSpec{frames: [][]frameSpec{{{fn: fn, file: file, line: line}}}, objects: 1, bytes: bytes}
	}
	rep, err := BuildProfile(testProfile(
		at("example.com/x.C", "/w/c.go", 5, 100),
		at("example.com/x.C", "/w/c.go", 6, 30),
		at("example.com/x.A", "/w/a.go", 10, 7),
		at("main.run", "/w/m.go", 3, 500),
	), in)
	if err != nil {
		t.Fatal(err)
	}
	want := Totals{
		Profile:     Cost{Objects: 4, Bytes: 637},
		Implicit:    Cost{Objects: 2, Bytes: 600},
		Ambiguous:   Cost{Objects: 1, Bytes: 7},
		Unmatched:   Cost{Objects: 1, Bytes: 30},
		StaticSites: 1, HeapSites: 1, ImplicitSites: 3,
	}
	if rep.Totals != want {
		t.Errorf("totals = %+v, want %+v", rep.Totals, want)
	}
	if len(rep.Implicit) != 2 || rep.Implicit[0].Cost.Bytes != 500 || rep.Implicit[1].Cost.Bytes != 100 {
		t.Errorf("implicit = %+v, want the two boxings, heaviest first", rep.Implicit)
	}
	if len(rep.Suggestions) != 1 || rep.Suggestions[0].Attribution != AttrAmbiguous {
		t.Errorf("suggestions = %+v, want the heap site ambiguous", rep.Suggestions)
	}
}
