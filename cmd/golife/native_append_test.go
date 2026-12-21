package main

import (
	"encoding/json"
	"fmt"
	"github.com/anicoll/alloy/internal/testexec"
	"os"
	"strings"
	"testing"
)

// runGenerations runs a fixture under the generation plan, optionally with
// a seeded incorrect plan, and returns the parsed result.
func runGenerations(t *testing.T, bin, fixture, mutate string, procs int) nativeResult {
	t.Helper()
	dir := fixtureDir("native_append", fixture)
	args := []string{"run", "-shadow=native", "-plan=generations"}
	if mutate != "" {
		args = append(args, "-plan-mutate="+mutate)
	}
	cmd := testexec.Command(bin, append(args, "-dir", dir, ".")...)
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
	r.complete = strings.Contains(r.out, "Analysis complete")
	return r
}

func countEvents(out, kind string) int {
	n := 0
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "ALLOY EVENT:") && strings.Fields(l)[4] == kind {
			n++
		}
	}
	return n
}

// The accepted plan retires exactly the generations the growth replaced and
// the run is clean: the analysis' claim that the previous generation is dead
// holds in the observed execution.
func TestGenerationPlanRetiresReplacedGenerations(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	for _, procs := range []int{1, 4} {
		r := runGenerations(t, bin, "loop_dead", "", procs)
		if len(r.classes) != 0 {
			t.Fatalf("a dead previous generation must retire cleanly\n%s", r.diagnose("a clean run"))
		}
		grows := countEvents(r.out, "append_grow")
		retired := countEvents(r.out, "generation_retire")
		replaced := countEvents(r.out, "generation_replace")
		if grows < 3 || replaced != grows {
			t.Fatalf("growth produced %d grows and %d new generations\n%s", grows, replaced, r.diagnose("one new generation per grow"))
		}
		// The first growth starts from nil, so it replaces nothing; every
		// later one retires the generation it replaced.
		if retired != grows-1 {
			t.Fatalf("retired %d generations for %d grows\n%s", retired, grows, r.diagnose(fmt.Sprintf("%d retirements", grows-1)))
		}
		if countEvents(r.out, "append_in_place") == 0 {
			t.Fatalf("growth within capacity must be observed as in place\n%s", r.diagnose("append_in_place events"))
		}
	}

	// The JSON report carries the same counts.
	out, _ := testexec.Command(bin, "run", "-shadow=native", "-plan=generations", "-format=json", "-dir", fixtureDir("native_append", "loop_dead"), ".").Output()
	var rep struct {
		Generations struct {
			InPlace     int `json:"appends_in_place"`
			Grown       int `json:"appends_grown"`
			Generations int `json:"generations"`
			Retired     int `json:"retired"`
		}
		Violations int
	}
	if err := json.Unmarshal(out, &rep); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if rep.Generations.Grown < 3 || rep.Generations.Retired != rep.Generations.Grown-1 || rep.Generations.InPlace == 0 || rep.Violations != 0 {
		t.Fatalf("generation summary inconsistent: %+v", rep)
	}
}

// Where the analysis finds a surviving alias it plans no retirement, and the
// observed run is clean; a plan that retires anyway is caught at the first
// read through the surviving header.
func TestSeededIncorrectGenerationRetirementIsDetected(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	for _, fixture := range []string{"retained_alias", "escaped_previous"} {
		for _, procs := range []int{1, 4} {
			t.Run(fmt.Sprintf("%s/P%d", fixture, procs), func(t *testing.T) {
				good := runGenerations(t, bin, fixture, "", procs)
				if len(good.classes) != 0 || countEvents(good.out, "generation_retire") != 0 {
					t.Fatalf("the analysis must not plan retirement past a surviving alias\n%s", good.diagnose("no retirement and no violation"))
				}
				bad := runGenerations(t, bin, fixture, "retire", procs)
				if !bad.has("use_after_free") || countEvents(bad.out, "generation_retire") == 0 {
					t.Fatalf("a wrong retirement was not detected\n%s", bad.diagnose("use_after_free after generation_retire"))
				}
			})
		}
	}
}

// Retiring on a wrong in-place assumption retires the generation still in
// use; the seeded plan is caught even though no previous generation exists.
func TestSeededWrongInPlaceAssumptionIsDetected(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	good := runGenerations(t, bin, "in_place", "", 1)
	if len(good.classes) != 0 || countEvents(good.out, "append_in_place") != 1 || countEvents(good.out, "append_grow") != 0 {
		t.Fatalf("the in-place append must be observed in place and clean\n%s", good.diagnose("one append_in_place"))
	}
	// A conditional wrong claim ("retire if replaced") retires nothing here.
	if r := runGenerations(t, bin, "in_place", "retire", 1); len(r.classes) != 0 {
		t.Fatalf("retire-if-replaced must not retire an in-place generation\n%s", r.diagnose("no violation"))
	}
	bad := runGenerations(t, bin, "in_place", "retire-always", 1)
	if !bad.has("use_after_free") {
		t.Fatalf("retiring the current generation was not detected\n%s", bad.diagnose("use_after_free"))
	}
}

// An append the instrumentation cannot follow is a coverage gap, not a clean
// verification.
func TestUntrackedAppendShapeIsAGap(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	r := runNativeFixture(t, buildGolife(t), fixtureDir("adversarial_gaps", "append_shape"), 1)
	found := false
	for _, g := range r.instrumentationGaps() {
		found = found || strings.Contains(g, "append: storage generation not tracked")
	}
	if !found || r.complete || len(r.classes) != 0 {
		t.Fatalf("expected a gap and an incomplete analysis\n%s", r.diagnose("an append gap, no violation, not complete"))
	}
}
