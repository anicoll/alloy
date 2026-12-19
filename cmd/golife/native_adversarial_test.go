package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNativeAdversarialDetection checks that native instrumentation detects
// the deliberately incorrect release decisions in testdata/adversarial
// independently of the ownership model, across GOMAXPROCS settings and
// repeated runs. release_before_goroutine and closure_alias are omitted:
// their violating access never executes in the observed schedule, so the
// *_observed variants force it to run.
func TestNativeAdversarialDetection(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := filepath.Join(t.TempDir(), "golife")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build golife: %v\n%s", err, out)
	}
	cases := map[string]string{
		"release_before_read":               "use_after_free",
		"surviving_subslice":                "use_after_free",
		"early_waitgroup_done":              "unsynchronized_release",
		"channel_signal_class":              "use_after_free",
		"duplicate_release":                 "double_release",
		"deferred_chain":                    "use_after_free",
		"reuse_alloc":                       "use_after_free",
		"release_before_goroutine_observed": "use_after_free",
		"closure_alias_observed":            "use_after_free",
		"transfer_after_release":            "use_after_free",
		"interior_pointer":                  "use_after_free",
	}
	for name, code := range cases {
		for _, procs := range []int{1, 2, 4} {
			for rep := 0; rep < 3; rep++ {
				t.Run(fmt.Sprintf("%s/P%d/%d", name, procs, rep), func(t *testing.T) {
					cmd := exec.Command(bin, "run", "-shadow=native", "-dir", filepath.Join("..", "..", "testdata", "adversarial", name), ".")
					cmd.Env = append(os.Environ(), fmt.Sprintf("GOMAXPROCS=%d", procs))
					out, _ := cmd.CombinedOutput()
					if !strings.Contains(string(out), "LIFETIME VIOLATION: "+code) {
						t.Fatalf("expected %s violation, got:\n%s", code, out)
					}
				})
			}
		}
	}
}

// TestVerifyEmitsReplayableFixture checks that a differential discrepancy
// writes a fixture that reproduces the same failure when verified again.
func TestVerifyEmitsReplayableFixture(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := filepath.Join(t.TempDir(), "golife")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build golife: %v\n%s", err, out)
	}
	root := t.TempDir()
	src := filepath.Join("..", "..", "testdata", "adversarial", "surviving_subslice")
	out, err := exec.Command(bin, "verify", "-differential", "-emit-fixture", root, "-dir", src, ".").CombinedOutput()
	if err == nil {
		t.Fatalf("expected a discrepancy (non-zero exit), got:\n%s", out)
	}
	fx := filepath.Join(root, "discrepancy_main")
	for _, f := range []string{"surviving_subslice.go", "expected_differential.json"} {
		if _, statErr := os.Stat(filepath.Join(fx, f)); statErr != nil {
			t.Fatalf("fixture missing %s: %v\n%s", f, statErr, out)
		}
	}
	exp, _ := os.ReadFile(filepath.Join(fx, "expected_differential.json"))
	if !strings.Contains(string(exp), "native_events") || !strings.Contains(string(exp), "access_after_release") {
		t.Fatalf("fixture lacks the event ordering:\n%s", exp)
	}
	replay, err := exec.Command(bin, "verify", "-differential", "-dir", fx, ".").CombinedOutput()
	if err == nil || !strings.Contains(string(replay), "native_violation_unpredicted") {
		t.Fatalf("fixture did not reproduce the discrepancy:\n%s", replay)
	}
}

// TestNativeCleanFixturesHaveNoViolations guards against false positives:
// identity flowing through var declarations and returned values must not
// produce violations.
func TestNativeCleanFixturesHaveNoViolations(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := filepath.Join(t.TempDir(), "golife")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build golife: %v\n%s", err, out)
	}
	for _, name := range []string{"native_identity_coverage"} {
		out, _ := exec.Command(bin, "run", "-shadow=native", "-dir", filepath.Join("..", "..", "testdata", name), ".").CombinedOutput()
		if strings.Contains(string(out), "LIFETIME VIOLATION") || !strings.Contains(string(out), "ALLOY EVENT") {
			t.Fatalf("%s: expected a clean instrumented run, got:\n%s", name, out)
		}
	}
}
