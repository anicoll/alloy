package nativeshadow

import (
	"slices"
	"strings"
	"testing"
)

// Three buffers of one site live at once, and each is released after its last
// use. Each seeded fault turns that correct plan into one that the ordinary
// checks report, and says nothing itself.
func TestSeededPlanFaultsAreReported(t *testing.T) {
	run := func(fault string) (codes []string, gaps []string) {
		tr := NewTracker()
		if fault != "" {
			tr.SeedPlan(fault)
		}
		bufs := [][]byte{make([]byte, 8), make([]byte, 8), make([]byte, 8)}
		for _, b := range bufs {
			tr.Allocate("site", "x.go:1", b)
		}
		for _, b := range bufs {
			tr.LoadValue(b, "x.go:2")
			tr.ReleaseValue(b, "x.go:3")
		}
		tr.Finish()
		for _, v := range tr.Violations() {
			codes = append(codes, v.Code)
		}
		return codes, tr.Gaps()
	}
	if codes, gaps := run(""); len(codes)+len(gaps) > 0 {
		t.Fatalf("the plan without a fault: %v, %v", codes, gaps)
	}
	for fault, want := range map[string]string{
		PlanDuplicate:       "double_release",
		PlanWrongInstance:   "use_after_free",
		PlanStaleGeneration: "double_release",
	} {
		codes, gaps := run(fault)
		if !slices.Contains(codes, want) || len(gaps) > 0 {
			t.Errorf("%s: want %s and no gap, got %v, %v", fault, want, codes, gaps)
		}
	}
}

// A seed that has nothing to act on is a gap, never a clean run. A release at
// the end of a scope is no part of a plan.
func TestASeedWithoutEffectIsAGap(t *testing.T) {
	for _, fault := range PlanFaults {
		tr := NewTracker().SeedPlan(fault)
		b := make([]byte, 8)
		tr.Allocate("site", "x.go:1", b)
		tr.ReleaseValue(b, "x.go:2", true)
		tr.Finish()
		if v := tr.Violations(); len(v) > 0 {
			t.Errorf("%s changed a release that no plan made: %v", fault, v)
		}
		if g := strings.Join(tr.Gaps(), "\n"); !strings.Contains(g, "changed no release") {
			t.Errorf("%s: want a gap, got %q", fault, g)
		}
	}
}

func TestAfterCallRunsBetweenTwoCalls(t *testing.T) {
	order := ""
	f := func(s string) string { order += s; return s }
	if got := AfterCall(f("a"), func() { order += "|" }) + f("b"); got != "ab" || order != "a|b" {
		t.Errorf("got %q in the order %q", got, order)
	}
}
