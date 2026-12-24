package nativetransform

import (
	"strings"
	"testing"
)

const twoCalls = `func sum(b []byte) int { return len(b) }

func run(n int) int {
	b := make([]byte, n)
	t := 0
	t += sum(b)
	t += sum(b)
	return t
}

func same(n int) int {
	b := make([]byte, n)
	return sum(b)*2 + sum(b)
}

func once(n int) int {
	b := make([]byte, n)
	return sum(b)
}

func main() { println(run(3), same(4), once(5)) }
`

func afterCall(t *testing.T, mutate, fn string, line int) (string, []string, PlanReport) {
	t.Helper()
	opts := DefaultOptions()
	opts.PlanMutate = mutate
	opts.Plan = []PlannedRelease{{File: "main.go", AllocLine: line, AllocCol: 7, ReleaseLine: line + 1, AllocFunc: "main." + fn, ReleaseFunc: "main." + fn, Site: "s", Rule: "r"}}
	code, gaps, rep := transformFilesOf(t, opts, "main.go", twoCalls)
	return code["main.go"], gaps, rep
}

func TestReleaseAfterCallParses(t *testing.T) {
	for s, want := range map[string]int{"after-call-1": 1, "after-call-12": 12, "after-call-0": 0, "after-call-": 0, "after-call-01": 0, "after-call-+1": 0, "1": 0, "": 0, "early": 0} {
		if got := ReleaseAfterCall(s); got != want {
			t.Errorf("%q: want %d, got %d", s, want, got)
		}
	}
}

// The plans for the first and the second call to one function differ in where
// the one release stands.
func TestASeededReleaseFollowsTheCallItNames(t *testing.T) {
	order := func(code, fn string, words ...string) bool {
		_, body, _ := strings.Cut(code, "func "+fn+"(")
		body, _, _ = strings.Cut(body, "\n}\n")
		for _, w := range words {
			i := strings.Index(body, w)
			if i < 0 {
				return false
			}
			body = body[i+len(w):]
		}
		return true
	}
	const release = "ReleaseValue(b,"
	for _, tc := range []struct {
		mutate, fn string
		line       int
		words      []string
	}{
		{"after-call-1", "run", 6, []string{"sum(b)", release, "right after call 1 of 2 to sum", "sum(b)"}},
		{"after-call-2", "run", 6, []string{"sum(b)", "sum(b)", release, "right after call 2 of 2 to sum"}},
		{"after-call-1", "same", 14, []string{"nativeshadow.AfterCall(sum(b)", release, "right after call 1 of 2 to sum", "sum(b)"}},
	} {
		code, gaps, rep := afterCall(t, tc.mutate, tc.fn, tc.line)
		if !order(code, tc.fn, tc.words...) || rep.Mapped != 1 {
			t.Errorf("%s in %s: want %q in this order and one mapped plan, got %+v, gaps %q:\n%s", tc.mutate, tc.fn, tc.words, rep, gaps, code)
		}
	}
}

func TestASeededReleaseWithoutItsCallIsAGap(t *testing.T) {
	for _, tc := range []struct {
		mutate, fn string
		line       int
	}{{"after-call-3", "run", 6}, {"after-call-1", "once", 19}} {
		code, gaps, _ := afterCall(t, tc.mutate, tc.fn, tc.line)
		if !strings.Contains(strings.Join(gaps, "\n"), "changed no release") || strings.Contains(code, "right after call") {
			t.Errorf("%s in %s: want a gap and no such release, got %q:\n%s", tc.mutate, tc.fn, gaps, code)
		}
	}
}

func TestPlanFaultsAreOffByDefault(t *testing.T) {
	if opts := DefaultOptions(); opts.PlanMutate != "" {
		t.Errorf("the default plan has the fault %q", opts.PlanMutate)
	}
	for mutate, want := range map[string]bool{"": false, "early": false, "duplicate": true, "wrong-instance": true, "stale-generation": true} {
		code, _, _ := afterCall(t, mutate, "run", 6)
		if got := strings.Contains(code, "SeedPlan"); got != want {
			t.Errorf("%q: the tracker is seeded: %v, want %v", mutate, got, want)
		}
	}
}
