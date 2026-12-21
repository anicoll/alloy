package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The subprocess-bound regression tests (#92 closeout, CIR-002..CIR-005).
// A target that never ends must make golife return soon after -timeout,
// report the run as incomplete and exit non-zero, and leave no process behind.

const (
	childTimeout = 2 * time.Second
	// slack is the allowance over -timeout for the kill and for reading output.
	slack = 5 * time.Second
	// outerLimit stops a baseline (unbounded) golife from hanging the suite.
	outerLimit = 40 * time.Second
)

// runWithin runs bin with args under a hard outer limit and reports output,
// exit code and elapsed time. A golife that does not return on its own is
// killed and reported with code -1.
func runWithin(t *testing.T, tmp, bin string, args ...string) (string, int, time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), outerLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "TMPDIR="+tmp) // private scratch dir: lets leftovers() see only this run's children
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	start := time.Now()
	out, err := cmd.CombinedOutput()
	el := time.Since(start)
	code := 0
	if ctx.Err() != nil {
		code = -1
	} else if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	return string(out), code, el
}

// leftovers lists live processes whose command line mentions marker.
func leftovers(marker string) []string {
	var found []string
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		b, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil {
			continue
		}
		if c := strings.ReplaceAll(string(b), "\x00", " "); strings.Contains(c, marker) {
			found = append(found, e.Name()+": "+c)
		}
	}
	return found
}

func TestRunNativeTimeoutIsIncomplete(t *testing.T) {
	bin := buildGolife(t)
	tmp := t.TempDir()
	for _, name := range []string{"sleep_forever", "spin_after_use", "deadlock"} {
		t.Run(name, func(t *testing.T) {
			dir := fixtureDir("timeouts", name)
			// Warm the build cache so elapsed time is dominated by the run.
			runWithin(t, tmp, bin, "run", "-shadow=native", "-timeout=1s", "-dir", dir, ".")
			out, code, el := runWithin(t, tmp, bin, "run", "-shadow=native", "-timeout="+childTimeout.String(), "-format=json", "-dir", dir, ".")
			if code == -1 {
				t.Fatalf("golife did not return within %v (timeout ignored)\n%s", outerLimit, out)
			}
			if code == 0 {
				t.Fatalf("exit 0 after a timeout; want non-zero\n%s", out)
			}
			if limit := childTimeout + slack + 25*time.Second; el > limit { // 25s: tidy+build allowance
				t.Errorf("returned after %v, want under %v", el, limit)
			}
			var rep struct {
				Complete      bool     `json:"complete"`
				ReportMissing bool     `json:"report_missing"`
				Gaps          []string `json:"gaps"`
			}
			i := strings.Index(out, "{")
			if i < 0 || json.Unmarshal([]byte(out[i:]), &rep) != nil {
				t.Fatalf("no JSON report:\n%s", out)
			}
			if rep.Complete || !rep.ReportMissing {
				t.Errorf("complete=%v report_missing=%v, want incomplete", rep.Complete, rep.ReportMissing)
			}
			if !strings.Contains(strings.Join(rep.Gaps, "\n"), "timed out after") {
				t.Errorf("no named timeout gap: %v", rep.Gaps)
			}
			if l := leftovers(tmp); len(l) > 0 {
				t.Errorf("orphaned instrumented process: %v", l)
			}
		})
	}
}

func TestRunNativeTimeoutText(t *testing.T) {
	bin := buildGolife(t)
	tmp := t.TempDir()
	out, code, _ := runWithin(t, tmp, bin, "run", "-shadow=native", "-timeout="+childTimeout.String(), "-dir", fixtureDir("timeouts", "sleep_forever"), ".")
	if code != 1 || !strings.Contains(out, "Analysis FAILED") || !strings.Contains(out, "timed out after") {
		t.Fatalf("exit=%d, want 1 with 'Analysis FAILED ... timed out after':\n%s", code, out)
	}
}

func TestVerifyTimeoutIsIncomplete(t *testing.T) {
	bin := buildGolife(t)
	tmp := t.TempDir()
	for _, name := range []string{"sleep_forever", "spin_after_use"} {
		t.Run(name, func(t *testing.T) {
			dir := fixtureDir("timeouts", name)
			out, code, el := runWithin(t, tmp, bin, "verify", "-differential", "-timeout="+childTimeout.String(), "-format=json", "-dir", dir, ".")
			if code == -1 {
				t.Fatalf("golife verify did not return within %v (timeout ignored)\n%s", outerLimit, out)
			}
			if code == 0 {
				t.Errorf("exit 0 after a timeout; want non-zero")
			}
			if limit := childTimeout + slack + 25*time.Second; el > limit {
				t.Errorf("returned after %v, want under %v", el, limit)
			}
			i := strings.Index(out, "{")
			var rep struct {
				OK     bool `json:"ok"`
				Native struct {
					Incomplete bool `json:"incomplete"`
				} `json:"native"`
				Diff struct {
					Gaps []string `json:"gaps"`
				} `json:"differential"`
			}
			if i < 0 || json.Unmarshal([]byte(out[i:]), &rep) != nil {
				t.Fatalf("no JSON report:\n%s", out)
			}
			if rep.OK || !rep.Native.Incomplete {
				t.Errorf("ok=%v incomplete=%v, want ok=false incomplete=true", rep.OK, rep.Native.Incomplete)
			}
			if !strings.Contains(strings.Join(rep.Diff.Gaps, "\n"), "timed out after") {
				t.Errorf("no named timeout gap: %v", rep.Diff.Gaps)
			}
			if l := leftovers(tmp); len(l) > 0 {
				t.Errorf("orphaned instrumented process: %v", l)
			}
		})
	}
}

func TestExecTimeoutIsIncomplete(t *testing.T) {
	bin := buildGolife(t)
	tmp := t.TempDir()
	dir := fixtureDir("timeouts", "sleep_20s")
	// Warm go's build cache so the measured time is the run.
	_ = testexecGoBuild(t, dir)
	out, code, el := runWithin(t, tmp, bin, "run", "-exec", "-timeout=3s", "-format=json", "-dir", dir, ".")
	if code == -1 {
		t.Fatalf("golife did not return within %v\n%s", outerLimit, out)
	}
	if el > 3*time.Second+slack {
		t.Errorf("returned after %v, want under %v (kill must reach the compiled target)", el, 3*time.Second+slack)
	}
	if code == 0 {
		t.Errorf("exit 0 after a -exec timeout; want non-zero\n%s", out)
	}
	i := strings.Index(out, "{")
	var rep struct {
		Complete bool     `json:"complete"`
		Gaps     []string `json:"gaps"`
		Target   struct {
			Completed bool `json:"completed"`
		} `json:"target_execution"`
	}
	if i < 0 || json.Unmarshal([]byte(out[i:]), &rep) != nil {
		t.Fatalf("no JSON report:\n%s", out)
	}
	if rep.Complete || rep.Target.Completed {
		t.Errorf("complete=%v target.completed=%v, want both false", rep.Complete, rep.Target.Completed)
	}
	if !strings.Contains(strings.Join(rep.Gaps, "\n"), "did not complete") {
		t.Errorf("no named gap: %v", rep.Gaps)
	}
	if l := leftovers(tmp); len(l) > 0 {
		t.Errorf("orphaned target process: %v", l)
	}
}

func testexecGoBuild(t *testing.T, dir string) error {
	t.Helper()
	c := exec.Command("go", "build", "-o", os.DevNull, ".")
	c.Dir = dir
	return c.Run()
}
