package main

import (
	"fmt"
	"strings"
	"testing"
)

// TestNativeRunResultSeparatesDiagnostics pins the behaviour the adversarial
// tests rely on: violation classes, instrumentation gaps and the execution
// status are reported separately, and a failure message carries everything
// needed to reproduce the run.
func TestNativeRunResultSeparatesDiagnostics(t *testing.T) {
	bin := buildGolife(t)
	r := runNativeFixture(t, bin, fixtureDir("adversarial", "release_before_read"), 2)
	if !r.has("use_after_free") || r.complete {
		t.Fatalf("expected a use_after_free run, got:\n%s", r.diagnose("use_after_free"))
	}
	msg := r.diagnose("use_after_free violation")
	for _, want := range []string{
		"expected: use_after_free violation",
		"observed violation classes: [use_after_free",
		"instrumentation gaps:",
		"execution status:",
		"GOMAXPROCS: 2",
		"events (seq goroutine kind object position):",
		"reproduce: GOMAXPROCS=2 golife run -shadow=native -dir ",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("diagnostic lacks %q:\n%s", want, msg)
		}
	}

	// A run that cannot build is an execution error, never a violation class.
	broken := runNativeFixture(t, bin, fixtureDir("does_not_exist"), 1)
	if broken.runErr == nil || len(broken.classes) != 0 {
		t.Fatalf("a failed run must carry an execution error and no violation class: %+v", broken)
	}
}

// TestNamedGoroutineSpawnIsTracked: `go f(args)` on a top-level function is
// lowered so the spawn is tracked. Behaviourally that means (a) no spawn gap,
// (b) the child appears as its own goroutine in the event order, (c) a
// correct program stays clean and (d) a premature release is attributed to
// the access in the child, under every GOMAXPROCS setting.
func TestNamedGoroutineSpawnIsTracked(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	cases := []struct {
		name, dir, want string
	}{
		{"joined", "native_sync/clean/named_goroutine_joined", ""},
		{"argument evaluated at the go statement", "native_sync/clean/named_goroutine_arg_snapshot", ""},
		{"early release", "native_sync/seeded/named_goroutine_early_release", "use_after_free"},
	}
	for _, c := range cases {
		for _, procs := range stableProcs {
			for rep := 0; rep < stressReps(2); rep++ {
				t.Run(fmt.Sprintf("%s/P%d/%d", c.name, procs, rep), func(t *testing.T) {
					r := runNativeFixture(t, bin, fixtureDir(strings.Split(c.dir, "/")...), procs)
					if strings.Contains(r.out, "spawn not tracked") {
						t.Fatalf("named go call reported as untracked\n%s", r.diagnose("a tracked spawn"))
					}
					if !strings.Contains(r.out, " 1 start ") {
						t.Fatalf("child goroutine never started under instrumentation\n%s", r.diagnose("a child goroutine start event"))
					}
					if strings.Contains(r.out, "panic:") {
						t.Fatalf("program misbehaved after lowering\n%s", r.diagnose("normal program behaviour"))
					}
					if c.want == "" {
						if len(r.classes) != 0 || !strings.Contains(r.out, "ALLOY EVENT") {
							t.Fatalf("positive control reported violations\n%s", r.diagnose("a clean run"))
						}
						return
					}
					if !r.has(c.want) || len(r.classes) != 1 {
						t.Fatalf("expected exactly %s\n%s", c.want, r.diagnose(c.want))
					}
				})
			}
		}
	}
}

// TestUnsupportedGoShapesFailClosed: go statements the instrumentation
// cannot track must be reported as coverage gaps and must never be reported
// as a completed verification, even when no violation is observed.
func TestUnsupportedGoShapesFailClosed(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	cases := map[string]string{
		"go_method":       "not a plain function name",
		"go_computed_arg": "computed argument",
		"go_func_value":   "not a top-level function of this package",
		"select_gap":      "select: channel synchronization not tracked",
	}
	for name, reason := range cases {
		for _, procs := range stableProcs {
			t.Run(fmt.Sprintf("%s/P%d", name, procs), func(t *testing.T) {
				r := runNativeFixture(t, bin, fixtureDir("adversarial_gaps", name), procs)
				found := false
				for _, g := range r.instrumentationGaps() {
					if strings.Contains(g, reason) {
						found = true
					}
				}
				if !found {
					t.Fatalf("expected a gap citing %q\n%s", reason, r.diagnose("a coverage gap: "+reason))
				}
				if r.complete {
					t.Fatalf("a program with an unsupported construct was reported as a completed analysis\n%s", r.diagnose("an incomplete analysis"))
				}
				if !strings.Contains(r.out, "Analysis incomplete") {
					t.Fatalf("incompleteness not reported\n%s", r.diagnose("Analysis incomplete"))
				}
				// Incomplete observation is not an incorrect lifetime decision.
				if len(r.classes) != 0 {
					t.Fatalf("a gap fixture must not be confused with a lifetime violation\n%s", r.diagnose("no violation class"))
				}
			})
		}
	}
}

// TestUnsynchronisedFixturesAreNotAcceptedAsSafe keeps the original racy
// channel_signal_class and early_waitgroup_done programs. Which violation
// class they report depends on whether main exits before the worker
// finishes, so the test does not pin a class; it pins that the programs are
// never treated as clean and never report an unrelated class.
func TestUnsynchronisedFixturesAreNotAcceptedAsSafe(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	allowed := map[string]bool{"use_after_free": true, "outstanding_release": true, "unsynchronized_release": true}
	for _, procs := range stableProcs {
		for rep := 0; rep < stressReps(2); rep++ {
			t.Run(fmt.Sprintf("P%d/%d", procs, rep), func(t *testing.T) {
				r := runNativeFixture(t, bin, fixtureDir("adversarial", "channel_signal_class_unsync"), procs)
				if len(r.classes) == 0 || r.complete {
					t.Fatalf("racy program accepted as clean\n%s", r.diagnose("some lifetime violation"))
				}
				for _, c := range r.classes {
					if !allowed[c] {
						t.Fatalf("unrelated diagnostic class %q\n%s", c, r.diagnose("one of use_after_free, outstanding_release, unsynchronized_release"))
					}
				}
			})
		}
	}
}
