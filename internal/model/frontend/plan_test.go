package frontend_test

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/model"
	"github.com/anicoll/alloy/internal/model/frontend"
)

const planSrc = `package main

func main() {
	b := make([]byte, 4)
	b[0] = 1
	_ = b[0]
}
`

// findInstrPos returns the position of the first instruction of op in
// the named modelled function, so tests do not hard-code SSA columns.
func findInstrPos(t *testing.T, prog *model.Program, fnName string, op model.Op) string {
	t.Helper()
	for _, fn := range prog.Functions {
		if fn.Name != fnName {
			continue
		}
		for _, in := range fn.Instrs {
			if in.Op == op {
				return in.Pos
			}
		}
	}
	t.Fatalf("no %s instruction in %s", op, fnName)
	return ""
}

func TestPlanAppliedReplacesScopeEndRelease(t *testing.T) {
	base, _ := frontend.Translate(map[string]string{"main.go": planSrc})
	allocPos := findInstrPos(t, base, "main", model.OpAlloc)
	readPos := findInstrPos(t, base, "main", model.OpRead)

	prog, _ := frontend.TranslateWithPlans(map[string]string{"main.go": planSrc}, []model.ReleasePlan{{
		AllocationPos: "/abs/main.go:" + strings.TrimPrefix(allocPos, "main.go:"),
		Releases: []model.PlanRelease{{
			Function: "example.com/pkg.main",
			AfterPos: "/abs/main.go:" + strings.TrimPrefix(readPos, "main.go:"),
		}},
	}})
	if len(prog.PlanOutcomes) != 1 || !prog.PlanOutcomes[0].Applied {
		t.Fatalf("plan outcomes=%+v, want one applied plan", prog.PlanOutcomes)
	}
	for _, fn := range prog.Functions {
		for _, in := range fn.Instrs {
			if in.Op == model.OpRelease && !in.Plan {
				t.Fatalf("scope-end release survived plan application: %+v", in)
			}
		}
	}
	if v := model.Verify(prog, model.Options{}); !v.Sound || !v.Complete {
		t.Fatalf("correct plan: verdict=%+v, want sound and complete", v)
	}
}

// TestSeededEarlyPlanReleaseDetected pins #117 AC 1/6 at the model
// level: a deliberately corrupted release (before the final read) must
// be caught as a use_after_free, not silently accepted.
func TestSeededEarlyPlanReleaseDetected(t *testing.T) {
	base, _ := frontend.Translate(map[string]string{"main.go": planSrc})
	allocPos := findInstrPos(t, base, "main", model.OpAlloc)
	writePos := findInstrPos(t, base, "main", model.OpWrite)

	prog, _ := frontend.TranslateWithPlans(map[string]string{"main.go": planSrc}, []model.ReleasePlan{{
		AllocationPos: "/abs/main.go:" + strings.TrimPrefix(allocPos, "main.go:"),
		Releases: []model.PlanRelease{{
			Function: "example.com/pkg.main",
			AfterPos: "/abs/main.go:" + strings.TrimPrefix(writePos, "main.go:"),
		}},
	}})
	if len(prog.PlanOutcomes) != 1 || !prog.PlanOutcomes[0].Applied {
		t.Fatalf("plan outcomes=%+v, want one applied plan", prog.PlanOutcomes)
	}
	v := model.Verify(prog, model.Options{})
	if v.Sound {
		t.Fatalf("seeded early release: verdict sound, want use_after_free violation")
	}
	found := false
	for _, e := range v.Errors {
		if e.Code == "use_after_free" {
			found = true
		}
	}
	if !found {
		t.Fatalf("seeded early release: errors=%+v, want a use_after_free", v.Errors)
	}
}

func TestUnmappablePlanNotApplied(t *testing.T) {
	base, _ := frontend.Translate(map[string]string{"main.go": planSrc})
	allocPos := findInstrPos(t, base, "main", model.OpAlloc)

	prog, _ := frontend.TranslateWithPlans(map[string]string{"main.go": planSrc}, []model.ReleasePlan{{
		AllocationPos: "/abs/main.go:" + strings.TrimPrefix(allocPos, "main.go:"),
		Releases: []model.PlanRelease{{
			Function: "example.com/pkg.main",
			AfterPos: "/abs/main.go:99:1",
		}},
	}})
	if len(prog.PlanOutcomes) != 1 || prog.PlanOutcomes[0].Applied {
		t.Fatalf("plan outcomes=%+v, want unapplied plan", prog.PlanOutcomes)
	}
	// The model's own scope-end proposal remains.
	seenScopeEnd := false
	for _, fn := range prog.Functions {
		for _, in := range fn.Instrs {
			if in.Op == model.OpRelease && !in.Plan {
				seenScopeEnd = true
			}
		}
	}
	if !seenScopeEnd {
		t.Fatal("unapplied plan: scope-end release missing")
	}
}
