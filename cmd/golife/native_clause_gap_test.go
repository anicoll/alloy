package main

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/testexec"
)

// A send the walker does not reach leaves the channel pairing wrong, and the
// run reports no violation. It must then be incomplete, never clean (#121).
func TestUnobservedStatementsAreNotClean(t *testing.T) {
	bin := buildGolife(t)
	// The gap each fixture must name; other gaps do not count.
	for name, want := range map[string]string{
		"switch":        "switch clause: not observed",
		"labeled":       "labeled statement: not observed",
		"typeswitch":    "type switch clause: not observed",
		"header":        "if init statement: not observed",
		"s_double":      "function literal instrumented twice",
		"s_range_kv":    "range assignment target: not observed",
		"s_range_bound": "range slice bound: not observed",
	} {
		t.Run(name, func(t *testing.T) {
			r := runNativeFixture(t, bin, fixtureDir("native_clause_gap", name), 4)
			if r.complete || !strings.Contains(strings.Join(r.gaps, "\n"), want) {
				t.Error(r.diagnose("an incomplete analysis naming the unobserved statements"))
			}
		})
	}
}

// Every consumer of a native run must treat it as incomplete.
func TestUnobservedStatementsReachEveryConsumer(t *testing.T) {
	bin := buildGolife(t)
	run := func(name string, args ...string) string {
		args = append(args, "-dir", fixtureDir("native_clause_gap", name), ".")
		out, _ := testexec.Command(bin, args...).CombinedOutput()
		return string(out)
	}
	t.Run("run", func(t *testing.T) {
		out := run("plain", "run", "-shadow=native", "-plan=scope")
		if strings.Contains(out, "Analysis complete") || !strings.Contains(out, "Analysis incomplete") {
			t.Error(out)
		}
	})
	t.Run("differential", func(t *testing.T) {
		out := run("plain", "verify", "-differential", "-format=json")
		if !strings.Contains(out, verdictIncompleteGaps) || !strings.Contains(out, "not observed") {
			t.Error(out)
		}
	})
	// coverage counts only observed_clean sites as natively observed.
	t.Run("reclaim_status", func(t *testing.T) {
		r := runReclaimPlan(t, bin, "native_clause_gap/reclaim", "")
		if len(r.PlanSites) != 1 || r.PlanSites[0].Native != reclaim.Unvalidated {
			t.Errorf("want one unvalidated site, got %+v", r)
		}
	})
}
