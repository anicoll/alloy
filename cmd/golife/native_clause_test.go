package main

import (
	"testing"

	"github.com/anicoll/alloy/internal/reclaim"
)

// A send inside a clause, a labeled loop or a literal in a nested block must
// be stamped exactly once: otherwise the later receive is paired with the
// wrong send and a race is reported as a clean run (#121).
func TestClauseSynchronizationIsObserved(t *testing.T) {
	bin := buildGolife(t)
	for name, want := range map[string]string{
		"switch":            "unsynchronized_release",
		"typeswitch":        "unsynchronized_release",
		"select":            "unsynchronized_release",
		"labeled":           "unsynchronized_release",
		"literal_in_block":  "unsynchronized_release",
		"use_after_release": "use_after_free",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := runNativeFixture(t, bin, fixtureDir("native_clause_sync", name), 4)
			if !r.has(want) {
				t.Error(r.diagnose(want))
			}
		})
	}
	t.Run("clean", func(t *testing.T) {
		t.Parallel()
		r := runNativeFixture(t, bin, fixtureDir("native_clause_sync", "clean"), 4)
		if len(r.classes) != 0 || !r.complete {
			t.Error(r.diagnose("a complete analysis without violations"))
		}
	})
}

// Clauses no longer stop a plan from being validated, unless its release has
// no place in the clause that allocates.
func TestReclaimPlanAroundClauses(t *testing.T) {
	bin := buildGolife(t)
	for fixture, want := range map[string]string{
		"native_clause_sync/reclaim":     reclaim.ObservedClean,
		"native_clause_gap/reclaim_exit": reclaim.Unvalidated,
	} {
		r := runReclaimPlan(t, bin, fixture, "")
		if len(r.PlanSites) != 1 || r.PlanSites[0].Native != want {
			t.Errorf("%s: want one %s site, got %+v", fixture, want, r)
		}
	}
}
