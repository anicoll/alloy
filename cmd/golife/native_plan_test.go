package main

import (
	"encoding/json"
	"github.com/anicoll/alloy/internal/testexec"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/nativetransform"
)

var eventRe = regexp.MustCompile(`ALLOY EVENT: (\d+) \d+ (\S+) \d+ (\S*)`)

type nativeEvent struct {
	seq        int
	kind, line string
}

func parseEvents(out string) []nativeEvent {
	var evs []nativeEvent
	for _, m := range eventRe.FindAllStringSubmatch(out, -1) {
		n, _ := strconv.Atoi(m[1])
		evs = append(evs, nativeEvent{n, m[2], m[3]})
	}
	return evs
}

// TestNativeValidatesAnalyserReleasePlan is the acceptance test from the
// issue: native shadow must catch a mistake in the exact release plan the
// analyser emits, not only in scope-exit / nil-assignment releases.
func TestNativeValidatesAnalyserReleasePlan(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	dir := filepath.Join("..", "..", "testdata", "native_plan", "final_subslice_read")

	// 1. The inferred plan: release immediately after the final read (line
	// 10, through a subslice), before the unrelated work, with no violation.
	out := runNative(t, bin, dir, nil)
	if strings.Contains(out, "LIFETIME VIOLATION") {
		t.Fatalf("inferred plan must be clean, got:\n%s", out)
	}
	evs := parseEvents(out)
	last := -1
	for i, e := range evs {
		if e.kind == "access" {
			last = i
		}
	}
	if last < 0 || last+1 >= len(evs) || evs[last].line != "main.go:10" ||
		evs[last+1].kind != "release" || evs[last+1].line != "main.go:10" {
		t.Fatalf("expected the release immediately after the final read at main.go:10, events: %+v", evs)
	}
	if len(evs) != last+2 {
		t.Fatalf("no events (e.g. a scope-exit release) expected after the planned release: %+v", evs)
	}

	// 2. Move only the proposed release before that read: the same program
	// must report an access after logical release, with all locations.
	out = runNative(t, bin, dir, nil, "-plan-mutate=before")
	want := "use_after_free - access to freed object #1 (allocated at main.go:6; released at main.go:10; accessed at main.go:10; generation 1)"
	if !strings.Contains(out, want) {
		t.Fatalf("expected %q in:\n%s", want, out)
	}

	// 3. The legacy scope policy is still available and does not validate
	// the plan (release at scope exit, never mutated).
	out = runNative(t, bin, dir, nil, "-plan=scope", "-plan-mutate=")
	if strings.Contains(out, "LIFETIME VIOLATION") {
		t.Fatalf("scope plan must be clean, got:\n%s", out)
	}
}

// TestNativeCrossFunctionPlanValidated: branch_two_exits proposes two
// releases in consume, not in the allocating build. Native places both
// on the callee parameter (#117 B4) and validates them instead of
// gapping them as cross-function.
func TestNativeCrossFunctionPlanValidated(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	out, _ := testexec.Command(bin, "run", "-shadow=native", "-format=json",
		"-dir", filepath.Join("..", "..", "testdata", "branch_two_exits"), ".").CombinedOutput()
	var rep struct {
		PlanValidated int `json:"plan_validated"`
		PlanAmbiguous int `json:"plan_ambiguous"`
	}
	if jerr := json.Unmarshal(out[strings.IndexByte(string(out), '{'):], &rep); jerr != nil {
		t.Fatalf("bad json: %v\n%s", jerr, out)
	}
	if rep.PlanValidated != 2 || rep.PlanAmbiguous != 0 {
		t.Fatalf("want 2 validated cross-function plans, got %+v\n%s", rep, out)
	}
}

// TestPlanDoesNotChangeAccessInstrumentation: access instrumentation must be
// independent of the predicted plan.
func TestPlanDoesNotChangeAccessInstrumentation(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "testdata", "native_plan", "final_subslice_read", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	count := func(code string) int {
		return strings.Count(code, "LoadValue(") + strings.Count(code, "StoreValue(")
	}
	base := nativetransform.DefaultOptions()
	base.Filename = "main.go"
	plain := nativetransform.Transform(src, base)
	planned := base
	planned.Plan = []nativetransform.PlannedRelease{{File: "main.go", AllocLine: 6, ReleaseLine: 10, AllocFunc: "f", ReleaseFunc: "f"}}
	withPlan := nativetransform.Transform(src, planned)
	if plain.Errors != nil || withPlan.Errors != nil {
		t.Fatal(plain.Errors, withPlan.Errors)
	}
	if count(string(plain.Code)) != count(string(withPlan.Code)) {
		t.Fatalf("access instrumentation changed with the plan: %d vs %d", count(string(plain.Code)), count(string(withPlan.Code)))
	}
}

// TestNativeJSONReport checks the machine-readable native report and the
// separately measured overhead.
func TestNativeJSONReport(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	dir := filepath.Join("..", "..", "testdata", "native_plan", "final_subslice_read")
	out := runNative(t, bin, dir, nil, "-format=json", "-overhead")
	var rep nativeJSON
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &rep); err != nil {
		t.Fatalf("not json: %v\n%s", err, out)
	}
	if rep.Mode != "native" || rep.AllocationsObserved != 1 || rep.LogicalReleases != 1 ||
		rep.AccessesObserved < 1 || rep.Violations != 0 || !rep.Complete || rep.PlanValidated != 1 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if rep.Overhead == nil || rep.Overhead.Runs != 5 || rep.Overhead.BaselineMillis <= 0 || rep.Overhead.NativeMillis <= 0 {
		t.Fatalf("overhead not measured: %+v", rep.Overhead)
	}

	// A violating run reports it and fails.
	out = runNative(t, bin, dir, nil, "-format=json", "-plan-mutate=before")
	var bad nativeJSON
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &bad); err != nil {
		t.Fatalf("not json: %v\n%s", err, out)
	}
	if bad.Violations != 1 || len(bad.ViolationDetails) != 1 || bad.ViolationDetails[0].Code != "use_after_free" {
		t.Fatalf("expected one use_after_free: %+v", bad)
	}
}

// TestNativeDiagnosticHasExecutionTrace: a violation is reported with the
// observed event ordering.
func TestNativeDiagnosticHasExecutionTrace(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	dir := filepath.Join("..", "..", "testdata", "native_plan", "final_subslice_read")
	out := runNative(t, bin, dir, nil, "-plan-mutate=before")
	for _, want := range []string{"Execution trace", "release #1 main.go:10", "access_after_release #1 main.go:10"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

// TestDifferentialFlagsInvalidatedPlan: an incorrect proposed release is a
// discrepancy against the analyser's plan, naming the candidate rule; the
// inferred plan is not.
func TestDifferentialFlagsInvalidatedPlan(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	dir := filepath.Join("..", "..", "testdata", "native_plan", "final_subslice_read")

	good, err := testexec.Command(bin, "verify", "-differential", "-dir", dir, ".").CombinedOutput()
	if err != nil || strings.Contains(string(good), "DISCREPANCIES") {
		t.Fatalf("inferred plan should verify, got err=%v:\n%s", err, good)
	}

	bad, err := testexec.Command(bin, "verify", "-differential", "-plan-mutate=before", "-dir", dir, ".").CombinedOutput()
	if err == nil {
		t.Fatalf("mutated plan should fail verification:\n%s", bad)
	}
	for _, want := range []string{"release_precedes_access", "a proposed release precedes a native access", "candidate rule: deterministic_reclamation_candidate"} {
		if !strings.Contains(string(bad), want) {
			t.Fatalf("missing %q in:\n%s", want, bad)
		}
	}
}
