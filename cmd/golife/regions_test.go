package main

import (
	"encoding/json"
	"github.com/anicoll/alloy/internal/testexec"
	"path/filepath"
	"testing"
)

type regionsOut struct {
	Summary struct{ Regions, Eligible, Declined int }
	Regions []struct {
		ID         string
		Kind       string
		Strategy   string
		Properties struct {
			Eligibility string `json:"transformation_eligibility"`
		}
	}
}

func TestRegionsCommandReportsCohort(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI")
	}
	bin := buildGolife(t)
	out, err := testexec.Command(bin, "regions", "-format=json", "-dir", filepath.Join("..", "..", "testdata", "region_cohort"), ".").Output()
	if err != nil {
		t.Fatalf("golife regions: %v", err)
	}
	var r regionsOut
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, out)
	}
	cohorts := 0
	for _, p := range r.Regions {
		if p.Kind == "iteration_cohort" {
			cohorts++
			if p.Properties.Eligibility != "eligible" || p.Strategy != "region_reuse" {
				t.Fatalf("cohort should be eligible: %+v", p)
			}
		}
	}
	if cohorts != 1 || r.Summary.Regions == 0 {
		t.Fatalf("expected one cohort: %+v", r.Summary)
	}
	if _, err := testexec.Command(bin, "regions", "-format=xml").CombinedOutput(); err == nil {
		t.Fatal("an unknown format must be rejected")
	}
}

func TestRegionsRejectsBadScope(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI")
	}
	bin := buildGolife(t)
	if out, err := testexec.Command(bin, "regions", "-scope=bogus", "-dir", filepath.Join("..", "..", "testdata", "region_cohort"), ".").CombinedOutput(); err == nil {
		t.Fatalf("an unknown scope must be rejected: %s", out)
	}
	out, err := testexec.Command(bin, "regions", "-include=fmt", "-format=json", "-dir", filepath.Join("..", "..", "testdata", "region_cohort"), ".").Output()
	if err != nil {
		t.Fatalf("dependency scope must be accepted: %v", err)
	}
	var r regionsOut
	if err := json.Unmarshal(out, &r); err != nil || r.Summary.Regions == 0 {
		t.Fatalf("bad output: %v", err)
	}
}
