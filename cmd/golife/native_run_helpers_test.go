package main

import (
	"fmt"
	"github.com/anicoll/alloy/internal/testexec"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// stressReps returns how many times each deterministic fixture runs per
// GOMAXPROCS setting. Normal CI uses a small number; set ALLOY_STRESS_REPS
// (for example 25) for the higher-repetition stress mode.
func stressReps(normal int) int {
	if v, err := strconv.Atoi(os.Getenv("ALLOY_STRESS_REPS")); err == nil && v > 0 {
		return v
	}
	return normal
}

// stableProcs are the GOMAXPROCS settings every deterministic fixture is
// exercised under.
var stableProcs = []int{1, 2, 4, 8}

var violationLine = regexp.MustCompile(`ALLOY LIFETIME VIOLATION: ([a-z_]+)`)

// nativeResult is one instrumented run, with the execution error kept
// separate from the lifetime diagnostics so a failed build or crash is not
// mistaken for (or masked by) an expected violation.
type nativeResult struct {
	dir      string
	procs    int
	out      string
	runErr   error
	classes  []string // distinct violation codes, sorted
	gaps     []string // "native shadow gap:" lines
	complete bool     // the run ended with "Analysis complete"
}

func runNativeFixture(t *testing.T, bin, dir string, procs int) nativeResult {
	t.Helper()
	cmd := testexec.Command(bin, "run", "-shadow=native", "-dir", dir, ".")
	cmd.Env = append(os.Environ(), fmt.Sprintf("GOMAXPROCS=%d", procs))
	b, err := cmd.CombinedOutput()
	r := nativeResult{dir: dir, procs: procs, out: string(b), runErr: err}
	seen := map[string]bool{}
	for _, m := range violationLine.FindAllStringSubmatch(r.out, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			r.classes = append(r.classes, m[1])
		}
	}
	sort.Strings(r.classes)
	for _, l := range strings.Split(r.out, "\n") {
		if strings.HasPrefix(l, "native shadow gap:") {
			r.gaps = append(r.gaps, l)
		}
	}
	r.complete = strings.Contains(r.out, "Analysis complete")
	return r
}

// diagnose renders everything needed to understand why a fixture did not
// behave as intended: what was expected, what was observed, which gaps were
// reported, the observed event order and how to reproduce the run.
func (r nativeResult) diagnose(expected string) string {
	var events []string
	for _, l := range strings.Split(r.out, "\n") {
		if strings.HasPrefix(l, "ALLOY EVENT:") {
			events = append(events, "  "+strings.TrimPrefix(l, "ALLOY EVENT: "))
		}
	}
	execErr := "none (exit status 0)"
	if r.runErr != nil {
		execErr = r.runErr.Error()
	}
	return fmt.Sprintf("expected: %s\nobserved violation classes: %v\ninstrumentation gaps: %v\nexecution status: %s\nGOMAXPROCS: %d\nevents (seq goroutine kind object position):\n%s\nreproduce: GOMAXPROCS=%d golife run -shadow=native -dir %s .\nfull output:\n%s",
		expected, r.classes, r.gaps, execErr, r.procs, strings.Join(events, "\n"), r.procs, r.dir, r.out)
}

func (r nativeResult) has(class string) bool {
	for _, c := range r.classes {
		if c == class {
			return true
		}
	}
	return false
}

// gapsOtherThanPlan returns the instrumentation gaps that are not release
// plan coverage notes.
func (r nativeResult) instrumentationGaps() []string {
	var out []string
	for _, g := range r.gaps {
		if !strings.Contains(g, "release plan") {
			out = append(out, g)
		}
	}
	return out
}

func fixtureDir(parts ...string) string {
	return filepath.Join(append([]string{"..", "..", "testdata"}, parts...)...)
}
