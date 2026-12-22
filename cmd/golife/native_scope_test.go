package main

import (
	"strings"
	"testing"
)

// Name state is per scope, and the instrumented program must build whatever
// scopes, labels and gotos the original uses (#121).
func TestNativeScopes(t *testing.T) {
	bin := buildGolife(t)
	const clean, gap = "", "gap"
	for name, want := range map[string]string{
		// A nested declaration must not end observation of the outer name.
		"fc_param":  "unsynchronized_release",
		"fc_shadow": "unsynchronized_release",
		// The shadowing declaration may hold the outer storage.
		"nd_race2":  "unsynchronized_release",
		"nd_field":  "use_after_free",
		"nd_map":    "use_after_free",
		"nd_range":  "use_after_free",
		"nd_call":   "use_after_free",
		"nd_recv":   "use_after_free",
		"nd_assert": "use_after_free",
		// Builds, and reports no violation.
		"append_local":      clean,
		"append_typeswitch": clean,
		"append_recv":       clean,
		"labeled_append":    clean,
		"if_append":         clean,
		"panic_clause":      clean,
		// The argument is evaluated before the release that precedes the panic.
		"panic_call":  clean,
		"goto_clause": clean,
		"if_goto":     clean,
		"return_call": clean,
		// Builds. The path taken returns early, which never releases.
		"plan_panic": "outstanding_release",
		// The planned release cannot be placed: a named gap, no violation.
		"escape_clause": gap,
		"if_escape":     gap,
		// A goto-target range over a computed operand is not wrapped.
		"goto_labeled_range": gap,
		"labeled_range_ret":  gap,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := runNativeFixture(t, bin, fixtureDir("native_scope", name), 4)
			if strings.Contains(r.out, "build failed") || !strings.Contains(r.out, "ALLOY EVENT") && !strings.Contains(r.out, "Analysis") {
				t.Fatal(r.diagnose("an instrumented program that builds"))
			}
			switch want {
			case clean, gap:
				if len(r.classes) != 0 {
					t.Error(r.diagnose("no violation"))
				}
				if want == gap && len(r.gaps) == 0 {
					t.Error(r.diagnose("a coverage gap"))
				}
			default:
				if !r.has(want) {
					t.Error(r.diagnose(want))
				}
			}
		})
	}
}

// A site whose planned release was not placed has not been validated: it must
// not count as natively observed.
func TestUnplacedReclaimPlanIsUnvalidated(t *testing.T) {
	bin := buildGolife(t)
	for name, mutate := range map[string]string{"rc_clause": "", "rc_block": "", "rc_bad": "force"} {
		t.Run(name, func(t *testing.T) {
			r := runReclaimPlan(t, bin, "native_scope/"+name, mutate)
			if len(r.PlanSites) != 1 || r.PlanSites[0].Native != "unvalidated" {
				t.Errorf("want one unvalidated site, got %+v", r)
			}
		})
	}
}
