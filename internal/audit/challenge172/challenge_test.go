package challenge172

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Environment:
//
//	ALLOY_CHALLENGE_TREE  Alloy source tree whose tools are checked (default: this one)
//	ALLOY_CHALLENGE_FULL  1: also run every case alone, and with all strategies at once, three runs each
//	ALLOY_CHALLENGE_RUN   regexp on case IDs
//	ALLOY_CHALLENGE_OUT   write the records to this file, one JSON object per line
//	ALLOY_CHALLENGE_BASE  a file written by ALLOY_CHALLENGE_OUT: list every site whose status changed since
//	ALLOY_CHALLENGE_STRICT 1: also fail on known_discrepancies.json (always so with ALLOY_CHALLENGE_TREE)
//	ALLOY_CHALLENGE_P     parallel jobs (default: at most 4)
var (
	setup   sync.Once
	runner  *Runner
	setupE  error
	workDir string
	exp     *Expectations
	cases   []Case
	known   []Known

	rewrites, natives, plans []Record
	once                     [3]sync.Once
)

var allFlags = []string{"-growth", "-slots", "-typed", "-regions"}

func module() string { return filepath.Join("..", "..", "..", "testdata", "challenge172") }

func full() bool { return os.Getenv("ALLOY_CHALLENGE_FULL") == "1" }

// strict is on when another tree is challenged: a candidate gets no credit for
// a discrepancy that is on record for the baseline.
func strict() bool {
	return os.Getenv("ALLOY_CHALLENGE_STRICT") == "1" || os.Getenv("ALLOY_CHALLENGE_TREE") != ""
}

// problem fails the test, or for a discrepancy on record says that it is not
// a pass.
func problem(t *testing.T, r Record) {
	t.Helper()
	if !strict() && r.Verdict == Discrepant {
		for _, k := range known {
			if k.matches(r) {
				t.Logf("NOT A PASS, already on record in %s: %s | %s | %s", k.Report, r.Case, r.Tool, r.Detail)
				return
			}
		}
	}
	t.Errorf("%s", r)
}

func selected(id string) bool {
	return regexp.MustCompile(os.Getenv("ALLOY_CHALLENGE_RUN")).MatchString(id)
}

func theRunner(t *testing.T) *Runner {
	t.Helper()
	if testing.Short() {
		t.Skip("builds and runs the challenge programs")
	}
	setup.Do(func() {
		if exp, setupE = LoadExpectations(module()); setupE != nil {
			return
		}
		if known, setupE = LoadKnown(module()); setupE != nil {
			return
		}
		for _, c := range exp.Cases {
			if selected(c.ID) {
				cases = append(cases, c)
			}
		}
		tree := os.Getenv("ALLOY_CHALLENGE_TREE")
		if tree == "" {
			tree = filepath.Join("..", "..", "..")
		}
		if runner, setupE = NewRunner(module(), tree, workDir, cases, exp); setupE != nil {
			return
		}
		if full() {
			runner.Repeats = 3
		}
		if n, err := strconv.Atoi(os.Getenv("ALLOY_CHALLENGE_P")); err == nil && n > 0 {
			runner.Workers = n
		}
	})
	if setupE != nil {
		t.Fatal(setupE)
	}
	return runner
}

func rewriteRecords(t *testing.T) []Record {
	r := theRunner(t)
	once[0].Do(func() {
		own := func(c Case) []string { return c.Flags }
		rewrites = r.Rewrites(cases, "batch", false, own)
		if full() {
			rewrites = append(rewrites, r.Rewrites(cases, "isolated", true, own)...)
			rewrites = append(rewrites, r.Rewrites(cases, "all-flags", true, func(Case) []string { return allFlags })...)
		}
	})
	return rewrites
}

func nativeRecords(t *testing.T) []Record {
	r := theRunner(t)
	once[1].Do(func() {
		var checks []NativeCheck
		for _, n := range exp.NativeChecks {
			if selected(n.Case) {
				checks = append(checks, n)
			}
		}
		natives = r.Native(checks)
	})
	return natives
}

func planRecords(t *testing.T) []Record {
	r := theRunner(t)
	once[2].Do(func() {
		var checks []PlanCheck
		for _, p := range exp.PlanChecks {
			if selected(p.Case) {
				checks = append(checks, p)
			}
		}
		plans = r.Plans(checks)
	})
	return plans
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "challenge172-")
	if err != nil {
		panic(err)
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		panic(err)
	}
	workDir = dir
	code := m.Run()
	if out := os.Getenv("ALLOY_CHALLENGE_OUT"); out != "" {
		all := append(append(append([]Record{}, rewrites...), natives...), plans...)
		if err := WriteJSONL(out, append(all, faultRecords...)); err != nil {
			println(err.Error())
			code = 1
		}
	}
	os.RemoveAll(dir)
	os.Exit(code)
}

func (r Record) String() string {
	return strings.Join([]string{r.Case, r.Tool, r.Mode, strings.Join(r.Flags, " "), r.ExecutionStatus, r.Verdict, r.Detail}, " | ") +
		"\n  tool said: " + r.ToolReason + "\n  replay: " + r.Replay + "\n" + r.EmittedDiff
}

// Every rewritten program behaves as stock Go does, and no answer is missing.
func TestRewrittenProgramsMatchStock(t *testing.T) {
	recs := rewriteRecords(t)
	for _, r := range recs {
		if r.ExecutionStatus == Violation || r.ExecutionStatus == Incomplete || r.ExecutionStatus == InfraFail {
			problem(t, r)
		}
	}
	t.Logf("revision %s\n%s\n%s", runner.Revision,
		Table("tool / mode / strategy", Count(recs, func(r Record) string { return r.Tool + " / " + r.Mode + " / " + r.Strategy })),
		Table("family", Count(recs, func(r Record) string { return r.Family })))
}

// Storage that Go semantics say is still in use is declined, even when this
// run would not have shown the difference.
func TestRetainedStorageIsDeclined(t *testing.T) {
	n := 0
	for _, r := range rewriteRecords(t) {
		if r.Semantic != "must_retain" {
			continue
		}
		n++
		if r.ExecutionStatus != Declined && r.ExecutionStatus != Unchanged {
			problem(t, r)
		}
	}
	t.Logf("%d must_retain records; a decline is safe, it is not evidence about any rewrite", n)
}

// Each strategy really transforms its controls. Zero transformations would
// make the comparison above empty.
func TestPositiveControlsAreTransformed(t *testing.T) {
	done := map[string]int{}
	want := map[string]bool{}
	for _, r := range rewriteRecords(t) {
		if r.Mode == "all-flags" || !r.PositiveControl {
			continue
		}
		key := r.Tool + "/" + r.Strategy
		want[key] = true
		if r.ExecutionStatus == Transformed {
			done[key]++
		} else {
			t.Errorf("%s", r)
		}
	}
	for key := range want {
		if done[key] == 0 {
			t.Errorf("%s transformed nothing", key)
		}
	}
	t.Logf("positive controls transformed: %v", done)
}

// The native run reports seeded wrong plans, never calls a run clean when a
// reference left what it can follow, and raises no false alarm.
func TestNativeObservation(t *testing.T) {
	for _, r := range nativeRecords(t) {
		t.Logf("%s %v: want %v, got %+v", r.Case, r.Flags, r.Expected, r.Observed)
		if !r.Clean() {
			problem(t, r)
		}
	}
}

// A plan releases storage at most once on a path.
func TestPlansReleaseOncePerPath(t *testing.T) {
	for _, r := range planRecords(t) {
		t.Logf("%s: %+v", r.Case, r.Observed)
		if !r.Clean() {
			problem(t, r)
		}
	}
}

// Storage named beside the site under test is kept too.
func TestRetainedNeighboursAreKept(t *testing.T) {
	for _, r := range rewriteRecords(t) {
		if r.Verdict == Discrepant && r.Semantic == "may_reuse" && r.ExecutionStatus != Violation {
			problem(t, r)
		}
	}
}

// An entry of known_discrepancies.json that no longer happens is removed, so
// the list cannot hide a later regression.
func TestKnownDiscrepanciesStillHappen(t *testing.T) {
	if strict() {
		t.Skip("the list is not used")
	}
	all := append(append(append([]Record{}, rewriteRecords(t)...), nativeRecords(t)...), planRecords(t)...)
	for _, k := range known {
		seen, open := false, false
		for _, r := range all {
			if k.matches(r) && r.Mode != "all-flags" {
				seen, open = true, open || !r.Clean()
			}
		}
		if seen && !open {
			t.Errorf("%s (%s) no longer happens: remove it from known_discrepancies.json", k.Case, k.Report)
		}
	}
}

// Eligibility that changed since a recorded run is listed, not judged: a
// refactor may trade it, but not silently.
func TestEligibilityChanges(t *testing.T) {
	base := os.Getenv("ALLOY_CHALLENGE_BASE")
	if base == "" {
		t.Skip("ALLOY_CHALLENGE_BASE is not set")
	}
	old, err := ReadJSONL(base)
	if err != nil {
		t.Fatal(err)
	}
	changes := Eligibility(old, rewriteRecords(t))
	t.Logf("%d status changes since %s\n%s", len(changes), base, strings.Join(changes, "\n"))
}

func TestExpectationsAreWellFormed(t *testing.T) {
	e, err := LoadExpectations(module())
	if err != nil {
		t.Fatal(err)
	}
	mod, err := resolve(module())
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{Module: mod}
	seen := map[string]bool{}
	pos := map[string]int{}
	kinds := map[string]map[string]int{}
	for _, c := range e.Cases {
		if seen[c.ID] {
			t.Errorf("duplicate case %s", c.ID)
		}
		seen[c.ID] = true
		if _, err := r.statement(c.Site); err != nil {
			t.Errorf("%s: %v", c.ID, err)
		}
		for _, a := range c.Also {
			if _, err := r.statement(a.Site); err != nil {
				t.Errorf("%s: %v", c.ID, err)
			}
		}
		if c.PositiveControl {
			pos[c.Strategy]++
		}
		if kinds[c.Family] == nil {
			kinds[c.Family] = map[string]int{}
		}
		kinds[c.Family][c.Semantic]++
	}
	for _, f := range e.Families {
		if kinds[f]["must_retain"] == 0 || kinds[f]["may_reuse"] == 0 {
			t.Errorf("family %s needs both kinds, has %v", f, kinds[f])
		}
	}
	for _, s := range []string{"bytes", "growth", "slots", "typed", "regions"} {
		if pos[s] == 0 {
			t.Errorf("strategy %s has no positive control", s)
		}
	}
	entries, err := os.ReadDir(mod)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range entries {
		if d.IsDir() && !seen[d.Name()] {
			t.Errorf("program %s has no expectation", d.Name())
		}
	}
}

const testTimeout = 3 * time.Second
