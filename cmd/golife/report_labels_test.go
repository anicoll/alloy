package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Tests for #92 closeout RPT-001..RPT-014: a report must not read as stronger
// than the evidence behind it. They run the built CLI against fixtures under
// testdata/reporting and read the text and JSON a user sees.

var (
	labelOnce sync.Once
	labelBin  string
	labelErr  error
)

func labelCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	labelOnce.Do(func() {
		dir, err := os.MkdirTemp("", "golife-labels")
		if err != nil {
			labelErr = err
			return
		}
		labelBin = filepath.Join(dir, "golife")
		if out, err := exec.Command("go", "build", "-o", labelBin, ".").CombinedOutput(); err != nil {
			labelErr = fmt.Errorf("build golife: %v\n%s", err, out)
		}
	})
	if labelErr != nil {
		t.Fatal(labelErr)
	}
	cmd := exec.Command(labelBin, args...)
	cmd.Dir = filepath.Join("..", "..")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func mustCLI(t *testing.T, args ...string) string {
	t.Helper()
	out, err := labelCLI(t, args...)
	if err != nil {
		t.Fatalf("golife %v: %v\n%s", args, err, out)
	}
	return out
}

func lineWith(out, prefix string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	return ""
}

func linesWith(out, prefix string) []string {
	var ls []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, prefix) {
			ls = append(ls, l)
		}
	}
	return ls
}

const (
	fxClean   = "./testdata/reporting/clean"
	fxChecked = "./testdata/reporting/checked"
	fxTrusted = "./testdata/reporting/trusted"
)

// RPT-001/007: "proven" is never printed without its basis, its pending
// obligations and whether anything independent ran.
func TestAnalysePropertiesAreQualifiedByBasis(t *testing.T) {
	out := mustCLI(t, "analyse", fxClean)
	props := linesWith(out, "properties")
	if len(props) == 0 {
		t.Fatalf("no properties lines:\n%s", out)
	}
	for _, l := range props {
		if !strings.Contains(l, "(") {
			t.Errorf("properties line has no qualification: %s", l)
		}
	}
	if !strings.Contains(out, "lifetime_safety=proven ownership_closure=proven bounded_retention=proven reclamation_progress=proven (inferred; 2 pending; not independently checked)") {
		t.Errorf("unchecked candidate must read inferred, pending and not independently checked:\n%s", out)
	}

	out = mustCLI(t, "analyse", fxChecked)
	if l := lineWith(out, "properties"); !strings.Contains(l, "(bounded model check passed; 2 pending)") {
		t.Errorf("model-checked site must still show its 2 pending obligations: %s", l)
	}

	out = mustCLI(t, "analyse", "-contracts=builtin", fxTrusted)
	if !strings.Contains(out, "lifetime_safety=conditional") || !strings.Contains(out, "(conditional on trusted assumptions; 1 pending; not independently checked)") {
		t.Errorf("trusted contract must stay visible on the properties line:\n%s", out)
	}
	if !strings.Contains(out, "conditional on assumption") {
		t.Errorf("iteration candidate must list the assumption it rests on (RPT-010):\n%s", out)
	}
	if !strings.Contains(out, "decision  iteration_candidate") {
		t.Errorf("iteration candidate must print its decision (RPT-010):\n%s", out)
	}
}

// RPT-006: a candidate and its release point are a report, not an
// authorisation to free memory.
func TestAnalyseCandidateIsReportOnly(t *testing.T) {
	out := mustCLI(t, "analyse", fxClean)
	const note = "(report only; nothing is freed)"
	if l := lineWith(out, "decision  candidate"); !strings.Contains(l, note) {
		t.Errorf("decision line lacks %q: %q", note, l)
	}
	if l := lineWith(out, "release   after"); !strings.Contains(l, note) {
		t.Errorf("release line lacks %q: %q", note, l)
	}
}

type analyseJSON struct {
	Sites []struct {
		Decision  string `json:"decision"`
		Assurance *struct {
			Basis                 string   `json:"basis"`
			IndependentlyChecked  bool     `json:"independently_checked"`
			Pending               []string `json:"pending"`
			AuthorisesReclamation *bool    `json:"authorises_reclamation"`
		} `json:"assurance"`
	} `json:"sites"`
	ModelCheck *struct {
		Verdict             string `json:"verdict"`
		Complete            bool   `json:"complete"`
		Violations          []any  `json:"violations"`
		ViolationsDiscarded int    `json:"violations_discarded"`
	} `json:"model_check"`
	VerificationSummary *struct {
		Sites                  int            `json:"sites"`
		Basis                  map[string]int `json:"basis"`
		PendingObligations     int            `json:"pending_obligations"`
		TrustedAssumptionSites int            `json:"trusted_assumption_sites"`
		ModelUnsupported       int            `json:"model_unsupported"`
		ModelViolation         int            `json:"model_violation"`
		AuthorisesReclamation  *bool          `json:"authorises_reclamation"`
	} `json:"verification_summary"`
}

func analyseJSONOf(t *testing.T, args ...string) analyseJSON {
	t.Helper()
	var rep analyseJSON
	if err := json.Unmarshal([]byte(mustCLI(t, append([]string{"analyse", "-format=json"}, args...)...)), &rep); err != nil {
		t.Fatal(err)
	}
	return rep
}

// RPT-001/002/003/007: per-site assurance and a verification summary.
func TestAnalyseJSONCarriesAssuranceAndSummary(t *testing.T) {
	rep := analyseJSONOf(t, fxClean)
	if rep.VerificationSummary == nil {
		t.Fatal("no verification_summary")
	}
	vs := rep.VerificationSummary
	if vs.Sites != len(rep.Sites) || vs.Basis["statically_inferred"] != 1 || vs.Basis["unknown"] != 1 {
		t.Errorf("summary basis counts wrong: %+v", vs)
	}
	if vs.PendingObligations != 2 {
		t.Errorf("pending obligations must stay visible in the summary: %+v", vs)
	}
	if vs.ModelUnsupported != 1 {
		t.Errorf("unsupported model translations must be counted: %+v", vs)
	}
	// The synthetic call-result site carries a localised model
	// violation, surfaced instead of discarded (#117 CC-011).
	if vs.ModelViolation != 1 {
		t.Errorf("model violations must be counted: %+v", vs)
	}
	if vs.AuthorisesReclamation == nil || *vs.AuthorisesReclamation {
		t.Errorf("summary must say authorises_reclamation=false: %+v", vs)
	}
	for _, s := range rep.Sites {
		a := s.Assurance
		if a == nil || a.Basis == "" || a.AuthorisesReclamation == nil || *a.AuthorisesReclamation {
			t.Fatalf("every site needs assurance with authorises_reclamation=false: %+v", s)
		}
		if a.IndependentlyChecked {
			t.Errorf("a model-unsupported site must not read as independently checked: %+v", a)
		}
		if s.Decision == "candidate" && (a.Basis != "statically_inferred" || len(a.Pending) != 2) {
			t.Errorf("unverified candidate: %+v", a)
		}
	}

	rep = analyseJSONOf(t, fxChecked)
	if a := rep.Sites[0].Assurance; a == nil || a.Basis != "bounded_verified" || !a.IndependentlyChecked || len(a.Pending) != 2 {
		t.Errorf("checked site keeps its pending obligations beside bounded_verified: %+v", a)
	}

	rep = analyseJSONOf(t, "-contracts=builtin", fxTrusted)
	if rep.VerificationSummary.TrustedAssumptionSites != 1 || rep.VerificationSummary.Basis["conditional_on_trusted_assumptions"] != 1 {
		t.Errorf("trusted-assumption sites must be counted: %+v", rep.VerificationSummary)
	}
}

// RPT-002: complete=true next to unsupported constructs is not success.
func TestModelCheckUnsupportedNeverReadsAsVerified(t *testing.T) {
	out := mustCLI(t, "analyse", fxClean)
	l := lineWith(out, "model_check sound=") + lineWith(out, "model_check verdict=")
	if !strings.Contains(l, "unsupported=2 (not verified)") || !strings.Contains(l, "verdict=unsupported") {
		t.Errorf("model_check line must mark unsupported as not verified: %q", l)
	}
	if strings.Contains(l, "complete=true ") && !strings.Contains(l, "complete=true (") {
		t.Errorf("complete must be qualified: %q", l)
	}
	if !strings.Contains(out, "violations discarded: 3") {
		t.Errorf("discarded violations must be stated:\n%s", out)
	}
	rep := analyseJSONOf(t, fxClean)
	if rep.ModelCheck == nil || rep.ModelCheck.Verdict != "unsupported" || rep.ModelCheck.ViolationsDiscarded != 3 || !rep.ModelCheck.Complete {
		t.Errorf("JSON verdict/discarded (complete stays unchanged): %+v", rep.ModelCheck)
	}
	if rep = analyseJSONOf(t, fxChecked); rep.ModelCheck.Verdict != "bounded_verified" {
		t.Errorf("checked fixture verdict: %+v", rep.ModelCheck)
	}
}

// RPT-004: the shadow model run follows one schedule.
func TestShadowModelCompleteIsSingleSchedule(t *testing.T) {
	out := mustCLI(t, "run", "-shadow=model", fxClean)
	if l := lineWith(out, "sound="); !strings.Contains(l, "complete=true (single shadow schedule)") {
		t.Errorf("complete must be qualified: %q", l)
	}
	var rep struct {
		Complete           bool  `json:"complete"`
		ScheduleExhaustive *bool `json:"schedule_exhaustive"`
	}
	if err := json.Unmarshal([]byte(mustCLI(t, "run", "-shadow=model", "-format=json", fxClean)), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.Complete || rep.ScheduleExhaustive == nil || *rep.ScheduleExhaustive {
		t.Errorf("complete is kept; schedule_exhaustive must be false: %+v", rep)
	}
}

// RPT-005: a clean native run observed one execution.
func TestNativeCleanRunIsNotUniversal(t *testing.T) {
	out := mustCLI(t, "run", "-shadow=native", fxClean)
	if !strings.Contains(out, "Analysis complete for this execution") || !strings.Contains(out, "not a soundness result") ||
		!strings.Contains(out, "no violations observed in instrumented execution") {
		t.Errorf("clean native text must be scoped to the execution:\n%s", out)
	}
	var rep struct {
		Complete bool   `json:"complete"`
		Scope    string `json:"scope"`
	}
	if err := json.Unmarshal([]byte(mustCLI(t, "run", "-shadow=native", "-format=json", fxClean)), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.Complete || rep.Scope != "single_observed_execution" {
		t.Errorf("complete is kept and scope added: %+v", rep)
	}
}

// RPT-008: model gaps are unsupported constructs; agreement is not claimed.
func TestDifferentialModelGapsAreNotAgreement(t *testing.T) {
	out, err := labelCLI(t, "verify", "-differential", fxClean)
	if err != nil {
		t.Fatalf("verify: %v\n%s", err, out)
	}
	if strings.Contains(out, "model and native agree") {
		t.Errorf("must not claim agreement with model gaps:\n%s", out)
	}
	if l := lineWith(out, "Unsupported constructs"); strings.Fields(l)[2] != "2" {
		t.Errorf("model gaps must be counted as unsupported constructs: %q", l)
	}
	if !strings.Contains(out, "unverified") {
		t.Errorf("conclusion must say unverified:\n%s", out)
	}
	var v struct {
		OK   bool `json:"ok"`
		Diff struct {
			ModelGaps int `json:"model_gaps"`
		} `json:"differential"`
	}
	if err := json.Unmarshal([]byte(mustCLI(t, "verify", "-differential", "-format=json", fxClean)), &v); err != nil {
		t.Fatal(err)
	}
	if !v.OK || v.Diff.ModelGaps != 2 {
		t.Errorf("ok and exit status unchanged; model_gaps counted: %+v", v)
	}
}

func TestDifferentialConclusionWording(t *testing.T) {
	if got := differentialConclusion(&DifferentialResult{ViolationsMatch: true}); !strings.Contains(got, "agree") {
		t.Errorf("no gaps: %q", got)
	}
	got := differentialConclusion(&DifferentialResult{ViolationsMatch: true, ModelGaps: 1})
	if strings.Contains(got, "agree\n") || strings.HasPrefix(got, "✓") || !strings.Contains(got, "1 unsupported") {
		t.Errorf("model gap: %q", got)
	}
}

// RPT-009/014: the reuse header and JSON name the conditional sites.
func TestReuseNamesConditionalSites(t *testing.T) {
	out := mustCLI(t, "reuse", "-trust-io-contract", fxTrusted)
	if l := lineWith(out, "golife reuse:"); !strings.Contains(l, "1 transformed (1 conditional on trusted assumptions)") {
		t.Errorf("header: %q", l)
	}
	var rep struct {
		Conditional int `json:"conditional"`
		Sites       []struct {
			Transformed bool   `json:"transformed"`
			Conditional bool   `json:"conditional"`
			Assumption  string `json:"assumption"`
		} `json:"sites"`
	}
	if err := json.Unmarshal([]byte(mustCLI(t, "reuse", "-trust-io-contract", "-format=json", fxTrusted)), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Conditional != 1 || len(rep.Sites) != 1 || !rep.Sites[0].Conditional || rep.Sites[0].Assumption == "" {
		t.Errorf("%+v", rep)
	}
	// Without the flag the site is rejected, carries no assumption and is not conditional.
	rep.Sites = nil
	if err := json.Unmarshal([]byte(mustCLI(t, "reuse", "-format=json", fxTrusted)), &rep); err != nil {
		t.Fatal(err)
	}
	for _, s := range rep.Sites {
		if !s.Transformed && (s.Assumption != "" || s.Conditional) {
			t.Errorf("rejected site reads as relying on an assumption: %+v", s)
		}
	}
}

// RPT-011: coverage -transform agrees with the default reuse engine and keeps
// assumption-dependent rewrites out of automatically_optimised.
func TestCoverageTransformDoesNotOverstate(t *testing.T) {
	type cov struct {
		SitesByCategory map[string]int `json:"sites_by_category"`
		Pipeline        struct {
			Stages []struct {
				Name   string `json:"name"`
				Weight struct {
					Sites int `json:"sites"`
				} `json:"weight"`
			} `json:"stages"`
		} `json:"pipeline"`
	}
	stage := func(c cov, name string) int {
		for _, s := range c.Pipeline.Stages {
			if s.Name == name {
				return s.Weight.Sites
			}
		}
		return -1
	}
	var c cov
	if err := json.Unmarshal([]byte(mustCLI(t, "coverage", "-transform", "-pipeline", "-format=json", fxTrusted)), &c); err != nil {
		t.Fatal(err)
	}
	if c.SitesByCategory["transformed"] != 0 || stage(c, "automatically_optimised") != 0 {
		t.Errorf("default reuse rejects this site without -trust-io-contract; coverage must not call it transformed: %+v", c)
	}
	c = cov{}
	if err := json.Unmarshal([]byte(mustCLI(t, "coverage", "-transform", "-trust-io-contract", "-pipeline", "-format=json", fxTrusted)), &c); err != nil {
		t.Fatal(err)
	}
	if stage(c, "automatically_optimised") != 0 || stage(c, "automatically_optimised_with_assumptions") != 1 {
		t.Errorf("an assumption-dependent rewrite must not be automatically_optimised: %+v", c.Pipeline.Stages)
	}
}

// Residual R5: `regions` and the strategy value must not read as proof or as
// an instruction to free.
func TestRegionsAndStrategyAreQualified(t *testing.T) {
	out := mustCLI(t, "regions", "-dir", "testdata/region_cohort", ".")
	l := lineWith(out, "  closure=proven")
	if !strings.Contains(l, "not independently checked") || !strings.Contains(l, "report only; nothing is freed") {
		t.Errorf("regions property line unqualified: %q\n%s", l, out)
	}
	out = mustCLI(t, "analyse", fxClean)
	if l := lineWith(out, "strategy    deterministic_reclamation_candidate"); !strings.Contains(l, "(report only; nothing is freed)") {
		t.Errorf("strategy line unqualified: %q", l)
	}
}

// Residual R3/R2: a run over zero sites verified and compared nothing.
func TestVacuousVerdictsSayNothingWasChecked(t *testing.T) {
	out := mustCLI(t, "analyse", "./testdata/reporting/empty")
	if !strings.Contains(out, "verdict=no_sites") || strings.Contains(out, "verdict=bounded_verified") {
		t.Errorf("zero-site analyse must not read as verified:\n%s", out)
	}
	out = mustCLI(t, "verify", "-differential", "./testdata/reporting/empty")
	if strings.Contains(out, "model and native agree") || !strings.Contains(out, "nothing was compared") {
		t.Errorf("zero-site differential must say nothing was compared:\n%s", out)
	}
}
