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
// their violating access never executes in the observed schedule.
func TestNativeAdversarialDetection(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := filepath.Join(t.TempDir(), "golife")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build golife: %v\n%s", err, out)
	}
	cases := map[string]string{
		"release_before_read":  "use_after_free",
		"surviving_subslice":   "use_after_free",
		"early_waitgroup_done": "unsynchronized_release",
		"channel_signal_class": "use_after_free",
		"duplicate_release":    "double_release",
		"deferred_chain":       "use_after_free",
		"reuse_alloc":          "use_after_free",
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
