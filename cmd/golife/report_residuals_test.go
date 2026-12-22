package main

import (
	"encoding/json"
	"math"
	"os"
	"runtime/pprof"
	"strings"
	"testing"
)

// Reporting residuals of #121.

// R6: a consumer reading one field must not mistake model gaps or an empty
// comparison for agreement. ok and the exit status are unchanged.
func TestDifferentialJSONVerdict(t *testing.T) {
	for _, tc := range []struct{ fixture, want string }{
		{fxClean, "incomplete_gaps"},
		{"./testdata/reporting/empty", "nothing_compared"},
		{fxTrusted, ""},
	} {
		var v struct {
			Verdict string `json:"verdict"`
			OK      bool   `json:"ok"`
		}
		out, _ := labelCLI(t, "verify", "-differential", "-format=json", tc.fixture)
		if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &v); err != nil {
			t.Fatalf("%s: %v\n%s", tc.fixture, err, out)
		}
		switch {
		case tc.want != "" && (v.Verdict != tc.want || !v.OK):
			t.Errorf("%s: verdict=%q ok=%v, want %q with ok unchanged", tc.fixture, v.Verdict, v.OK, tc.want)
		case v.Verdict == "":
			t.Errorf("%s: no verdict", tc.fixture)
		}
	}
}

func TestDifferentialVerdictValues(t *testing.T) {
	for _, tc := range []struct {
		src, want string
	}{
		{`{"matched_positions":["a.go:1"]}`, "agree"},
		{`{"native_violations":["access_after_release"],"model_gaps":1}`, "violations"},
		{`{"discrepancies":[{"category":"untracked_access"}]}`, "violations"},
		{`{"matched_positions":["a.go:1"],"native_gaps":1}`, "incomplete_gaps"},
		{`{}`, "nothing_compared"},
	} {
		var d DifferentialResult
		if err := json.Unmarshal([]byte(tc.src), &d); err != nil {
			t.Fatal(err)
		}
		if got := differentialVerdict(&d, &NativeReport{}, 0); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.src, got, tc.want)
		}
	}
	var d DifferentialResult
	if got := differentialVerdict(&d, &NativeReport{Incomplete: true}, 0); got != "incomplete_gaps" {
		t.Errorf("incomplete native run: %q", got)
	}
}

// R7: the candidate ratio says how much of it rests on assumptions and offers
// the ratio without them.
func TestCoverageStatesAssumptionDependence(t *testing.T) {
	type cov struct {
		Ratio         *float64 `json:"candidate_site_coverage"`
		Unconditional *float64 `json:"candidate_site_coverage_unconditional"`
		Dependent     *int     `json:"candidate_assumption_dependent_sites"`
	}
	args := []string{"coverage", "-transform", "-trust-io-contract"}
	var c cov
	if err := json.Unmarshal([]byte(mustCLI(t, append(args, "-format=json", fxTrusted)...)), &c); err != nil {
		t.Fatal(err)
	}
	if c.Ratio == nil || c.Unconditional == nil || c.Dependent == nil || *c.Dependent != 1 {
		t.Fatalf("missing fields or wrong count: %+v", c)
	}
	// Four heap sites, two covered, one of those assumption-dependent.
	if math.Abs(*c.Ratio-0.5) > 1e-9 || math.Abs(*c.Unconditional-0.25) > 1e-9 {
		t.Errorf("ratio=%v unconditional=%v", *c.Ratio, *c.Unconditional)
	}
	l := lineWith(mustCLI(t, append(args, fxTrusted)...), "Candidate coverage")
	if !strings.Contains(l, "includes 1 assumption-dependent") {
		t.Errorf("text: %q", l)
	}
}

// R8: an allowlisted helper name is not verification, and a release inserted
// into the instrumentation has not necessarily run.
func TestReportingWording(t *testing.T) {
	out := mustCLI(t, "verify", "-differential", fxClean)
	if strings.Contains(out, "releases validated") || strings.Contains(out, "a validated release") ||
		!strings.Contains(out, "Analyser releases instrumented") {
		t.Errorf("verify wording:\n%s", out)
	}
	prof := t.TempDir() + "/p.prof"
	f, err := os.Create(prof)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// Any allocation profile will do: only the header line is checked.
	if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
		t.Fatal(err)
	}
	out = mustCLI(t, "provenance", "-dir", "testdata/provenance", "-profile", prof, ".")
	if strings.Contains(out, "verified helper") || !strings.Contains(out, "version-allowlisted helper") {
		t.Errorf("provenance wording:\n%s", out)
	}
}

// A model run that skipped a branch or was cut short has not agreed with
// anything, though model_gaps does not count it.
func TestDifferentialVerdictCountsModelShortfalls(t *testing.T) {
	d := &DifferentialResult{MatchedPositions: []string{"a.go:1"}}
	if got := differentialVerdict(d, &NativeReport{}, 1); got != "incomplete_gaps" {
		t.Errorf("verdict = %q, want incomplete_gaps", got)
	}
}
