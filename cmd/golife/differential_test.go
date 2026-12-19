package main

import (
	"testing"

	"github.com/anicoll/alloy/internal/model"
)

func categories(r *DifferentialResult) map[string]bool {
	m := map[string]bool{}
	for _, d := range r.Discrepancies {
		m[d.Category] = true
	}
	return m
}

func TestDifferentialNativePathAbsentFromModel(t *testing.T) {
	native := &NativeReport{Events: []NativeEvent{{Kind: "alloc", ObjectID: 1, Pos: "a.go:5"}}}

	// Model reaches nothing and declares no gap: discrepancy.
	r := buildDifferential(&model.ShadowReport{}, native, nil, nil)
	if !categories(r)["native_path_absent_from_model"] {
		t.Fatalf("expected native_path_absent_from_model, got %+v", r.Discrepancies)
	}

	// With a declared model gap the same difference is only unverified.
	r = buildDifferential(&model.ShadowReport{Unsupported: []string{"store of object into global"}}, native, nil, nil)
	if len(r.Discrepancies) != 0 || !r.Explained {
		t.Fatalf("declared gap should explain the difference: %+v", r)
	}
}

func TestDifferentialAssumedSynchronizationAndEarlyRelease(t *testing.T) {
	native := &NativeReport{
		PlanSites: []string{"a.go:5", "b.go:9"},
		Violations: []NativeViolation{
			{Code: "unsynchronized_release", Message: "release of object #1 at a.go:20 is not ordered after access by goroutine G1 at a.go:12 (allocated at a.go:5)"},
			{Code: "use_after_free", Message: "access to freed object #2 (allocated at b.go:9; released at b.go:11; accessed at b.go:12; generation 1)"},
			{Code: "use_after_free", Message: "access to freed object #3 (allocated at c.go:1; released at c.go:2; accessed at c.go:3; generation 1)"},
		},
	}
	r := buildDifferential(&model.ShadowReport{}, native, nil, nil)
	c := categories(r)
	if !c["model_assumed_synchronization_absent"] || !c["release_precedes_access"] {
		t.Fatalf("expected plan discrepancies, got %+v", r.Discrepancies)
	}
	// c.go is not an analyser-planned site: only the generic category applies to it.
	n := 0
	for _, d := range r.Discrepancies {
		if d.Category == "release_precedes_access" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("release_precedes_access should only cover planned sites, got %d: %+v", n, r.Discrepancies)
	}
}

func TestDifferentialOutstandingReleaseIsCompared(t *testing.T) {
	native := &NativeReport{Violations: []NativeViolation{{Code: "outstanding_release", Message: "allocation #1 from a.go:5 was never released"}}}
	r := buildDifferential(&model.ShadowReport{}, native, nil, nil)
	if !categories(r)["native_violation_unpredicted"] {
		t.Fatalf("outstanding_release must take part in the comparison: %+v", r.Discrepancies)
	}
}
