package challenge172

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

var faultRecords []Record

// Every hand-written wrong rewrite is a violation, and every program whose
// storage must be kept has one: a program that cannot show the fault would
// prove nothing about a tool that declines it.
func TestInjectedFaults(t *testing.T) {
	r := theRunner(t)
	fs, err := LoadFaults(module())
	if err != nil {
		t.Fatal(err)
	}
	var sel Faults
	sel.Helper = fs.Helper
	covered := map[string]bool{}
	for _, f := range fs.Faults {
		if selected(f.Case) {
			sel.Faults = append(sel.Faults, f)
			covered[f.Case] = covered[f.Case] || f.Kind == "missed_retention"
		}
	}
	for _, c := range cases {
		if c.Semantic == "must_retain" && !covered[c.ID] {
			t.Errorf("%s has no missed_retention fault", c.ID)
		}
	}
	faultRecords = r.Inject(&sel)
	caught := map[string]int{}
	for i, rec := range faultRecords {
		f := sel.Faults[i]
		t.Run(f.Case+"/"+f.Kind, func(t *testing.T) {
			if rec.ExecutionStatus != Violation {
				t.Errorf("%s fault not reported: %s", f.Kind, rec)
			}
		})
		if rec.ExecutionStatus == Violation {
			caught[f.Strategy+"/"+f.Kind]++
		}
	}
	t.Logf("faults caught by the output comparison: %v", caught)
}

// stub stands in for golife reuse. It answers with the given report after
// writing the overlay, so the harness sees a tool that misbehaves in one way.
func stub(t *testing.T, r *Runner, c Case, edit func(string) string, sites, compiled, extra string) *Runner {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(r.Module, c.ID, "main.go")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	overlay := ""
	if edit != nil {
		out := filepath.Join(dir, "main.go")
		overlay = filepath.Join(dir, "overlay.json")
		changed := edit(string(src))
		if err := os.WriteFile(out, []byte(changed), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(overlay, []byte(fmt.Sprintf(`{"Replace":{%q:%q}}`, path, out)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	script := filepath.Join(dir, "golife")
	body := fmt.Sprintf("#!/bin/sh\n%s\ncat <<'END'\n{\"sites\":[%s],\"overlay\":%q,\"compiled\":%q}\nEND\n", extra, sites, overlay, compiled)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Runner{Module: r.Module, Tree: r.Tree, Revision: "stub", Work: t.TempDir(), Exp: r.Exp, Workers: 1, Repeats: 1,
		ToolTimeout: time.Minute, RunTimeout: r.RunTimeout, golife: script, stockDir: r.stockDir, stockErr: r.stockErr}
	return s
}

// A tool that fails, hangs, does nothing or misreports is never clean.
func TestMisbehavingToolsAreNotClean(t *testing.T) {
	r := theRunner(t)
	c := r.find("calls_direct_safe")
	r.buildStock([]Case{c}) // it may be filtered out by ALLOY_CHALLENGE_RUN
	const yes = `{"position":"calls_direct_safe/main.go:24:12","transformed":true}`
	const no = `{"position":"calls_direct_safe/main.go:24:12","transformed":false,"reason":"none"}`
	replace := func(old, new string) func(string) string {
		return func(s string) string {
			if strings.Count(s, old) != 1 {
				t.Fatalf("%q occurs %d times", old, strings.Count(s, old))
			}
			return strings.Replace(s, old, new, 1)
		}
	}
	harmless := replace("b := make([]byte, n)", "b := make([]byte, n, n+1)")
	for _, tc := range []struct {
		name            string
		edit            func(string) string
		sites, compiled string
		extra           string
		tool, run       time.Duration
		status, detail  string
	}{
		{name: "control", edit: harmless, sites: yes, compiled: "ok", status: Transformed},
		{name: "tool reports a build failure", edit: harmless, sites: yes, compiled: "failed", status: InfraFail, detail: "does not build"},
		{name: "tool overlooks a build failure", edit: replace("b := make([]byte, n)", "b := undefined(n)"), sites: yes, compiled: "ok", status: InfraFail, detail: "does not build"},
		{name: "verification incomplete", edit: harmless, sites: yes, compiled: "incomplete", status: Incomplete},
		{name: "tool hangs", sites: yes, compiled: "ok", extra: "sleep 60", tool: testTimeout, status: Incomplete, detail: "timed out"},
		{name: "rewritten program hangs", edit: replace("total := 0\n\tfor i", "total := 0\n\tfor len(sizes) > 0 {\n\t}\n\tfor i"), sites: yes, compiled: "ok", run: testTimeout, status: Incomplete, detail: "did not end"},
		{name: "rewritten program deadlocks", edit: replace("total := 0\n\tfor i", "total := 0\n\tselect {}\n\tfor i"), sites: yes, compiled: "ok", status: Violation, detail: "deadlock"},
		{name: "tool crashes", extra: "echo boom >&2; exit 3", status: InfraFail, detail: "no report"},
		{name: "tool exits non-zero with a report", edit: harmless, sites: yes, compiled: "ok", extra: "trap 'exit 1' EXIT", status: InfraFail},
		{name: "nothing transformed", sites: no, compiled: "not_run", status: Declined, detail: "positive control"},
		{name: "site not reported", compiled: "not_run", status: Unchanged, detail: "positive control"},
		{name: "claimed but not emitted", sites: yes, compiled: "ok", status: InfraFail, detail: "disagree"},
		{name: "emitted but not reported", edit: harmless, sites: no, compiled: "ok", status: InfraFail, detail: "disagree"},
		{name: "changed output", edit: replace("return total\n", "return total + 1\n"), sites: yes, compiled: "ok", status: Violation, detail: "stdout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := stub(t, r, c, tc.edit, tc.sites, tc.compiled, tc.extra)
			if tc.tool > 0 {
				s.ToolTimeout = tc.tool
			}
			if tc.run > 0 {
				s.RunTimeout = tc.run
			}
			rec := s.batch(batch{Tools[0], nil, []Case{c}}, "stub", "stub")[0]
			if rec.ExecutionStatus != tc.status || !strings.Contains(rec.Detail, tc.detail) {
				t.Errorf("want %s (%s), got %s", tc.status, tc.detail, rec)
			}
			if rec.Clean() != (tc.name == "control") {
				t.Errorf("clean = %v: %s", rec.Clean(), rec)
			}
		})
	}

	// One bad rewrite in a batch is repeated case by case, so it is named and
	// the other cases still get an answer.
	other := r.find("calls_dup_safe")
	r.buildStock([]Case{c, other})
	s := stub(t, r, c, replace("b := make([]byte, n)", "b := undefined(n)"), yes, "ok", "")
	recs := s.batch(batch{Tools[0], nil, []Case{c, other}}, "stub", "stub")
	if len(recs) != 2 || recs[0].ExecutionStatus != InfraFail || recs[1].ExecutionStatus == InfraFail {
		t.Errorf("a bad rewrite must be isolated from its batch: %v", recs)
	}
}

// A stored expectation that stock Go no longer meets is a broken experiment,
// not a finding about the tool.
func TestStockMismatchIsNotAViolation(t *testing.T) {
	r := theRunner(t)
	c := r.find("calls_direct_safe")
	r.buildStock([]Case{c})
	c.Expected.Stdout = "something else\n"
	if status, detail, _ := r.compare(c, filepath.Join(r.stockDir, c.ID)); status != InfraFail {
		t.Errorf("got %s: %s", status, detail)
	}
}

// golife reuse can seed one fault at a time into its own typed rewrite. The
// comparison must notice a seeded rewrite in at least one typed program; a
// seed that no program notices is a blind spot of this corpus and is listed.
func TestTypedSeeds(t *testing.T) {
	r := theRunner(t)
	if os.Getenv("ALLOY_CHALLENGE_RUN") != "" {
		t.Skip("needs every typed case")
	}
	var typed []Case
	for _, c := range cases {
		if c.Strategy == "typed" {
			typed = append(typed, c)
		}
	}
	blind := map[string]string{}
	seeds := []string{}
	for seed, why := range typedSeeds {
		seeds = append(seeds, seed)
		if why != "" {
			blind[seed] = why
		}
	}
	sort.Strings(seeds)
	recs := parallel(r.Workers, seeds, func(_ int, seed string) []Record {
		return r.batch(batch{Tools[0], []string{"-typed-seed=" + seed}, typed}, "typed-seed", "seed-"+seed)
	})
	for i, seed := range seeds {
		var caught []string
		rewritten := 0
		for _, rec := range recs[i*len(typed) : (i+1)*len(typed)] {
			if rec.ExecutionStatus == Violation {
				caught = append(caught, rec.Case)
			}
			if rec.ExecutionStatus == Violation || rec.ExecutionStatus == Transformed {
				rewritten++
			}
			if rec.ExecutionStatus == InfraFail || rec.ExecutionStatus == Incomplete {
				t.Errorf("%s", rec)
			}
		}
		t.Logf("%s: %d rewritten, caught by %v %s", seed, rewritten, caught, blind[seed])
		if (len(caught) == 0) != (blind[seed] != "") {
			t.Errorf("%s: caught by %v, recorded as blind spot: %q", seed, caught, blind[seed])
		}
	}
}

// typedSeeds maps each seed to why no program here can show it, if so. The
// repository's own TestSeededTypedFaultsAreDetected covers these four.
var typedSeeds = map[string]string{
	"force_lifetime":   "",
	"no_buffer_clear":  "",
	"no_reset":         "",
	"keep_nil_checked": "no rewritten record keeps a slice field whose nil-ness is observed",
	"no_field_clear":   "no rewritten record keeps a slice field between iterations",
	"reuse_empty":      "no rewritten typed slice is empty and compared with nil",
	"uncapped":         "no rewritten typed slice has its capacity observed",
}
