package main

import (
	"fmt"
	"github.com/anicoll/alloy/internal/testexec"
	"os"
	"strings"
	"testing"
)

// runSlots runs a fixture under the slot plan, optionally with a seeded
// incorrect plan, and returns the parsed result.
func runSlotFixture(t *testing.T, bin, fixture, mutate string, procs int) nativeResult {
	t.Helper()
	dir := fixtureDir("native_slots", fixture)
	args := []string{"run", "-shadow=native", "-plan=slots"}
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

// Replacements the analysis accepts are retired and the run is clean; the
// events say what happened to each slot.
func TestSlotPlanRetiresReplacedValuesCleanly(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	for _, procs := range []int{1, 4} {
		r := runSlotFixture(t, bin, "clean_replace", "", procs)
		// `range c.slots[i]` is not observed (#121), so the run is
		// incomplete; it still reports no violation.
		if len(r.classes) != 0 || r.complete || !strings.Contains(r.out, "range operand: not observed") {
			t.Fatalf("an eligible replacement must have no violation\n%s", r.diagnose("no violation and the range gap"))
		}
		// Six puts into two slots: each slot is created once and replaced
		// twice; every replacement retires the previous value.
		creates, replaces, retires := countEvents(r.out, "entry_create"), countEvents(r.out, "entry_replace"), countEvents(r.out, "entry_retire")
		if creates != 2 || replaces != 4 || retires != 4 {
			t.Fatalf("slot events: %d creates, %d replaces, %d retires\n%s", creates, replaces, retires, r.diagnose("2 creates, 4 replaces, 4 retires"))
		}
	}
	r := runSlotFixture(t, bin, "evict", "", 1)
	if len(r.classes) != 0 || countEvents(r.out, "entry_evict") != 1 || countEvents(r.out, "entry_create") != 2 {
		t.Fatalf("eviction then refill: want 1 evict and 2 creates\n%s", r.diagnose("a clean run with entry_evict"))
	}
}

// For every shape where a reader can outlive the replacement, the analysis
// declines to retire and the run reports no violation; a plan seeded to
// retire anyway is caught at the surviving reader's next access, whatever
// kind of reader it is (a value read before the store, a returned alias, a
// lock-protected getter, a goroutine, a borrowed input the caller still
// owns). The accepted run is incomplete: these readers keep the slot's
// storage where the tracker does not follow it (#121).
func TestSeededRetirementIsDetectedAtTheSurvivingReader(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	for _, fx := range []string{"surviving_reader", "returned_alias", "locked_getter", "concurrent_reader", "borrowed_input"} {
		for _, procs := range []int{1, 4} {
			accepted := runSlotFixture(t, bin, fx, "", procs)
			// These readers keep the slot's storage in places the tracker
			// does not follow (#121), so the run is incomplete.
			if len(accepted.classes) != 0 || accepted.complete || !strings.Contains(accepted.out, storedRefGap) {
				t.Errorf("%s: the analysis' own plan must not retire a surviving value\n%s", fx, accepted.diagnose("no violation and the stored-reference gap"))
			}
			if n := countEvents(accepted.out, "entry_retire"); n != 0 {
				t.Errorf("%s: the declined plan must retire nothing, got %d retirements", fx, n)
			}
			seeded := runSlotFixture(t, bin, fx, "retire", procs)
			if !seeded.has("use_after_free") {
				t.Errorf("%s (GOMAXPROCS=%d): a retirement the analysis declined must be detected\n%s", fx, procs, seeded.diagnose("use_after_free"))
			}
		}
	}
}

// A mutex protects retrieval of the header, not the reader's use of the
// storage: even with every access locked, the retained alias is caught.
func TestLockDoesNotBoundReaderLifetimeNatively(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	seeded := runSlotFixture(t, bin, "locked_getter", "retire", 1)
	if !seeded.has("use_after_free") {
		t.Fatalf("the locked getter's result must be caught after retirement\n%s", seeded.diagnose("use_after_free"))
	}
}
