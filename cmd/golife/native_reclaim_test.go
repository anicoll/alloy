package main

import (
	"encoding/json"
	"github.com/anicoll/alloy/internal/testexec"
	"path/filepath"
	"strings"
	"testing"
)

type reclaimPlanRun struct {
	Violations int `json:"violations"`
	Details    []struct {
		Code, Message string
	} `json:"violation_details"`
	PlanSites []struct {
		Static string `json:"static"`
		Native string `json:"native"`
	} `json:"plan_sites"`
}

func runReclaimPlan(t *testing.T, bin, fixture string, mutate string) reclaimPlanRun {
	t.Helper()
	args := []string{"run", "-shadow=native", "-plan=reclaim", "-format=json"}
	if mutate != "" {
		args = append(args, "-plan-mutate="+mutate)
	}
	args = append(args, "-dir", filepath.Join("..", "..", "testdata", fixture), ".")
	out, _ := testexec.Command(bin, args...).Output()
	var r reclaimPlanRun
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("%s: bad JSON: %v\n%s", fixture, err, out)
	}
	return r
}

// TestNativeVerifiesReclamationPlans: a valid iteration reuse plan is observed
// clean; seeded invalid plans (early release, forcing a reuse plan on a loop
// whose alias survives the back edge, or on a buffer a goroutine still reads)
// are detected as access after logical reuse.
func TestNativeVerifiesReclamationPlans(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)

	r := runReclaimPlan(t, bin, "native_reclaim_ok", "")
	if r.Violations != 0 || len(r.PlanSites) != 1 || r.PlanSites[0].Native != "observed_clean" || r.PlanSites[0].Static != "satisfied" {
		t.Fatalf("valid plan must be observed clean: %+v", r)
	}

	// Its `if err := write(buffer)` header is not observed (#121), so the
	// run cannot vouch for the plan.
	r = runReclaimPlan(t, bin, "native_reclaim_ifend", "")
	if r.Violations != 0 || len(r.PlanSites) != 1 || r.PlanSites[0].Native != "unvalidated" {
		t.Fatalf("a loop body ending in an if statement must still get a verdict: %+v", r)
	}

	r = runReclaimPlan(t, bin, "native_reclaim_carried", "")
	if len(r.PlanSites) != 0 {
		t.Fatalf("the analyser must not plan reuse for the loop-carried alias: %+v", r.PlanSites)
	}

	for _, c := range []struct{ fixture, mutate string }{
		{"native_reclaim_ok", "early"},
		{"native_reclaim_carried", "force"},
		{"native_reclaim_goroutine", "force"},
	} {
		r := runReclaimPlan(t, bin, c.fixture, c.mutate)
		if len(r.PlanSites) != 1 || r.PlanSites[0].Native != "violated" {
			t.Errorf("%s/%s: seeded invalid plan not detected: %+v", c.fixture, c.mutate, r)
			continue
		}
		found := false
		for _, d := range r.Details {
			if d.Code == "use_after_free" && strings.Contains(d.Message, "access after logical reuse") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s/%s: expected an access-after-logical-reuse diagnostic, got %+v", c.fixture, c.mutate, r.Details)
		}
	}
}

type regionPlanRun struct {
	Violations int `json:"violations"`
	Details    []struct {
		Code, Message string
	} `json:"violation_details"`
	Regions *struct {
		Created, Allocations, Releases, Resets, Generations int
	} `json:"regions"`
	PlanSites []struct {
		Native string `json:"native"`
	} `json:"plan_sites"`
}

func runRegionPlan(t *testing.T, bin, fixture, mutate string) regionPlanRun {
	t.Helper()
	args := []string{"run", "-shadow=native", "-plan=regions", "-format=json"}
	if mutate != "" {
		args = append(args, "-plan-mutate="+mutate)
	}
	args = append(args, "-dir", filepath.Join("..", "..", "testdata", fixture), ".")
	out, _ := testexec.Command(bin, args...).Output()
	var r regionPlanRun
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("%s: bad JSON: %v\n%s", fixture, err, out)
	}
	return r
}

// TestNativeVerifiesRegionPlans: the source instrumenter emits region
// identities and generations for an eligible cohort, a valid plan is observed
// clean, and seeded incorrect region plans (early release, a forced region
// over a loop-carried alias) are detected as access after region release.
func TestNativeVerifiesRegionPlans(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	r := runRegionPlan(t, bin, "native_region_ok", "")
	if r.Violations != 0 || len(r.PlanSites) != 3 {
		t.Fatalf("valid region plan must cover the three members and be clean: %+v", r)
	}
	for _, s := range r.PlanSites {
		if s.Native != "observed_clean" {
			t.Fatalf("member not observed clean: %+v", r.PlanSites)
		}
	}
	if g := r.Regions; g == nil || g.Created != 1 || g.Allocations != 15 || g.Resets != 4 || g.Generations != 5 || g.Releases < 5 {
		t.Fatalf("one region, five generations of three members expected: %+v", g)
	}

	for _, c := range []struct{ fixture, mutate string }{
		{"native_region_ok", "early"},
		{"native_reclaim_carried", "force"},
	} {
		r := runRegionPlan(t, bin, c.fixture, c.mutate)
		found := false
		for _, d := range r.Details {
			if d.Code == "region_access_after_release" {
				found = true
			}
		}
		violated := false
		for _, s := range r.PlanSites {
			if s.Native == "violated" {
				violated = true
			}
		}
		if !found || !violated {
			t.Errorf("%s/%s: seeded invalid region plan not detected: %+v", c.fixture, c.mutate, r)
		}
	}
}

// TestNativeVerifiesTypedPlans: the logical generations of a pointer-
// containing record are observed natively. A valid typed reuse plan is clean
// across every iteration; a record that survives the back edge gets no plan;
// seeded incorrect typed plans (released before its last use, or forced onto
// a record the next iteration still reads) are detected as access to a
// record's storage after its logical reuse.
func TestNativeVerifiesTypedPlans(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)

	// The fixture reads r.Items and r.Next in headers, which are not
	// observed (#121): no violation, but no native verdict either.
	r := runReclaimPlan(t, bin, "native_typed_ok", "")
	if r.Violations != 0 || len(r.PlanSites) != 1 || r.PlanSites[0].Native != "unvalidated" || r.PlanSites[0].Static != "satisfied" {
		t.Fatalf("valid typed plan must have no violation: %+v", r)
	}

	r = runReclaimPlan(t, bin, "native_typed_carried", "")
	if len(r.PlanSites) != 0 {
		t.Fatalf("a record read by the next iteration must not be planned for reuse: %+v", r.PlanSites)
	}

	for _, c := range []struct{ fixture, mutate, rule string }{
		{"native_typed_ok", "early", "typed_reuse"},
		{"native_typed_carried", "force", "buffer_reuse [seeded"},
	} {
		r := runReclaimPlan(t, bin, c.fixture, c.mutate)
		violated := false
		for _, s := range r.PlanSites {
			if s.Native == "violated" {
				violated = true
			}
		}
		found := false
		for _, d := range r.Details {
			if d.Code == "use_after_free" && strings.Contains(d.Message, c.rule) {
				found = true
			}
		}
		if !violated || !found {
			t.Errorf("%s/%s: seeded incorrect typed plan not detected (violated=%v): %+v", c.fixture, c.mutate, violated, r.Details)
		}
	}
}

// A correct program has no violation when no plan covers its storage and the
// run falls back to scope exit: the reclaim plan declines native_reclaim_carried,
// and the slot plan says nothing about storage that comes from a conversion.
func TestNativeFallbackDoesNotFlagCorrectPrograms(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs instrumented programs")
	}
	bin := buildGolife(t)
	for _, c := range []struct{ fixture, plan, gap string }{
		{"native_reclaim_carried", "reclaim", "outlives its variable's scope"},
		{"native_early_exit", "analyser", ""},
		{"native_early_exit", "reclaim", ""},
		{"native_slot_conversion", "slots", "was not seen allocated"},
	} {
		out, err := testexec.Command(bin, "run", "-shadow=native", "-plan="+c.plan, "-dir", fixtureDir(c.fixture), ".").CombinedOutput()
		if err != nil || strings.Contains(string(out), "VIOLATION") || !strings.Contains(string(out), c.gap) {
			t.Errorf("%s/%s: want no violation and gap %q (%v)\n%s", c.fixture, c.plan, c.gap, err, out)
		}
		if c.gap == "" && !strings.Contains(string(out), "Analysis complete") {
			t.Errorf("%s/%s: want a complete run\n%s", c.fixture, c.plan, out)
		}
	}
}
