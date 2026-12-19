package main

import (
	"encoding/json"
	"os/exec"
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
	out, _ := exec.Command(bin, args...).Output()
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

	r = runReclaimPlan(t, bin, "native_reclaim_ifend", "")
	if r.Violations != 0 || len(r.PlanSites) != 1 || r.PlanSites[0].Native != "observed_clean" {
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
