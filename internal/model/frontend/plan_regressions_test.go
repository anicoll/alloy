package frontend_test

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/model"
	"github.com/anicoll/alloy/internal/model/frontend"
)

// findAllInstrPos returns every position of op in the named function,
// in instruction order.
func findAllInstrPos(t *testing.T, prog *model.Program, fnName string, op model.Op) []string {
	t.Helper()
	var out []string
	for _, fn := range prog.Functions {
		if fn.Name != fnName {
			continue
		}
		for _, in := range fn.Instrs {
			if in.Op == op {
				out = append(out, in.Pos)
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("no %s instructions in %s", op, fnName)
	}
	return out
}

func absPos(p string) string { return "/abs/" + p }

func hasCode(v *model.Verdict, code string) bool {
	for _, e := range v.Errors {
		if e.Code == code {
			return true
		}
	}
	return false
}

// TestBranchedEarlyPlanReleaseDetected pins verifier finding 1:
// inserting a plan release into a branched function must adjust
// OpJump/OpBranch targets, or the release escapes and a later access
// becomes unreachable (silently sound).
func TestBranchedEarlyPlanReleaseDetected(t *testing.T) {
	src := `package main

var total int

func main() {
	buf := make([]byte, 4)
	buf[0] = 1
	if total != 1 {
		buf[1] = 2
	}
	_ = buf[0]
}
`
	base, _ := frontend.Translate(map[string]string{"main.go": src})
	allocPos := findInstrPos(t, base, "main", model.OpAlloc)
	// WRITE #0 is buf[0]=1; WRITE #1 is the true-branch buf[1]=2.
	writes := findAllInstrPos(t, base, "main", model.OpWrite)
	if len(writes) < 2 {
		t.Fatalf("want at least 2 writes, got %v", writes)
	}
	prog, _ := frontend.TranslateWithPlans(map[string]string{"main.go": src}, []model.ReleasePlan{{
		AllocationPos: absPos(allocPos),
		Releases:      []model.PlanRelease{{Function: "example.com/pkg.main", AfterPos: absPos(writes[1])}},
	}})
	if len(prog.PlanOutcomes) != 1 || !prog.PlanOutcomes[0].Applied {
		t.Fatalf("outcomes=%+v, want applied plan", prog.PlanOutcomes)
	}
	v := model.Verify(prog, model.Options{})
	if v.Sound || !hasCode(v, "use_after_free") {
		t.Fatalf("branched early release: verdict=%+v, want use_after_free", v)
	}
}

// TestMultiplePlansDoNotShiftAnchors pins verifier finding 2: one
// plan's insertion must not shift another plan's anchor.
func TestMultiplePlansDoNotShiftAnchors(t *testing.T) {
	src := `package main

func main() {
	a := make([]byte, 4)
	a[0] = 1
	_ = a[0]
	b := make([]byte, 4)
	b[0] = 2
	_ = b[0]
}
`
	base, _ := frontend.Translate(map[string]string{"main.go": src})
	allocs := findAllInstrPos(t, base, "main", model.OpAlloc)
	reads := findAllInstrPos(t, base, "main", model.OpRead)
	if len(allocs) < 2 || len(reads) < 2 {
		t.Fatalf("allocs=%v reads=%v", allocs, reads)
	}
	prog, _ := frontend.TranslateWithPlans(map[string]string{"main.go": src}, []model.ReleasePlan{
		{AllocationPos: absPos(allocs[0]), Releases: []model.PlanRelease{{Function: "example.com/pkg.main", AfterPos: absPos(reads[0])}}},
		{AllocationPos: absPos(allocs[1]), Releases: []model.PlanRelease{{Function: "example.com/pkg.main", AfterPos: absPos(reads[1])}}},
	})
	for _, oc := range prog.PlanOutcomes {
		if !oc.Applied {
			t.Fatalf("outcomes=%+v, want both plans applied", prog.PlanOutcomes)
		}
	}
	if v := model.Verify(prog, model.Options{}); !v.Sound || !v.Complete {
		t.Fatalf("two correct plans: verdict=%+v, want sound and complete", v)
	}
}

// TestWrongObjectPlanReleaseNotApplied pins verifier finding 3: a
// plan whose anchor operand denotes a different allocation must not
// be applied (and must not be deduped away against the right plan).
func TestWrongObjectPlanReleaseNotApplied(t *testing.T) {
	src := `package main

func main() {
	a := make([]byte, 4)
	a[0] = 1
	b := make([]byte, 4)
	b[0] = 2
	_ = b[0]
	_ = a[0]
}
`
	base, _ := frontend.Translate(map[string]string{"main.go": src})
	allocs := findAllInstrPos(t, base, "main", model.OpAlloc)
	reads := findAllInstrPos(t, base, "main", model.OpRead)
	if len(allocs) < 2 || len(reads) < 2 {
		t.Fatalf("allocs=%v reads=%v", allocs, reads)
	}
	// a's plan releases after b's read (wrong object); b's plan
	// releases after its own read (right object).
	prog, _ := frontend.TranslateWithPlans(map[string]string{"main.go": src}, []model.ReleasePlan{
		{AllocationPos: absPos(allocs[0]), Releases: []model.PlanRelease{{Function: "example.com/pkg.main", AfterPos: absPos(reads[0])}}},
		{AllocationPos: absPos(allocs[1]), Releases: []model.PlanRelease{{Function: "example.com/pkg.main", AfterPos: absPos(reads[0])}}},
	})
	if len(prog.PlanOutcomes) != 2 {
		t.Fatalf("outcomes=%+v, want two", prog.PlanOutcomes)
	}
	if prog.PlanOutcomes[0].Applied {
		t.Fatalf("wrong-object plan applied: %+v", prog.PlanOutcomes[0])
	}
	if !strings.Contains(prog.PlanOutcomes[0].Reason, "not the planned allocation") {
		t.Fatalf("wrong-object reason=%q, want denotes-not-planned", prog.PlanOutcomes[0].Reason)
	}
	if !prog.PlanOutcomes[1].Applied {
		t.Fatalf("correct plan not applied: %+v", prog.PlanOutcomes[1])
	}
	// a keeps its scope-end release; exactly one plan release exists.
	planReleases, scopeEnd := 0, 0
	for _, fn := range prog.Functions {
		for _, in := range fn.Instrs {
			if in.Op == model.OpRelease {
				if in.Plan {
					planReleases++
				} else {
					scopeEnd++
				}
			}
		}
	}
	if planReleases != 1 || scopeEnd != 1 {
		t.Fatalf("plan releases=%d scope-end=%d, want 1 and 1", planReleases, scopeEnd)
	}
	if v := model.Verify(prog, model.Options{}); !v.Sound {
		t.Fatalf("verdict=%+v, want sound (a at scope end, b at its read)", v)
	}
}
