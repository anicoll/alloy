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
		// Builds, and reports no violation.
		"append_local":      clean,
		"append_typeswitch": clean,
		"append_recv":       clean,
		"labeled_append":    clean,
		"if_append":         clean,
		"panic_clause":      clean,
		"goto_clause":       clean,
		"if_goto":           clean,
		"return_call":       clean,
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
