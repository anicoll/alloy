package nativetransform

import (
	"strings"
	"testing"
)

func crossOpts(plan PlannedRelease) TransformOptions {
	opts := DefaultOptions()
	opts.Filename = "main.go"
	opts.Plan = []PlannedRelease{plan}
	return opts
}

func crossPlan(allocLine, releaseLine int, allocFunc, releaseFunc string) PlannedRelease {
	return PlannedRelease{
		File: "main.go", AllocLine: allocLine, ReleaseLine: releaseLine,
		AllocFunc: "example.com/pkg." + allocFunc, ReleaseFunc: "example.com/pkg." + releaseFunc, Site: "s",
	}
}

func countReleaseValue(code, name string) int {
	return strings.Count(code, "ReleaseValue("+name+",")
}

// Defect 1: taint must be cleared by reassignment from unrelated
// storage. `b = other` means b no longer denotes the planned
// allocation, so the callee placement must gap.
func TestCrossFunctionOverwriteGaps(t *testing.T) {
	src := []byte("package main\n\n" +
		"func consume(p []byte) {\n\t_ = p[0]\n}\n\n" +
		"func launch() {\n\tb := make([]byte, 4)\n\tother := make([]byte, 4)\n\tb = other\n\tconsume(b)\n}\n\n" +
		"func main() {\n\tlaunch()\n}\n")
	res := Transform(src, crossOpts(crossPlan(8, 4, "launch", "consume")))
	if res.Plan.Mapped != 0 || res.Plan.Ambiguous != 1 {
		t.Fatalf("overwrite: want gap, got %+v\n%s", res.Plan, res.Code)
	}
	if countReleaseValue(string(res.Code), "b") == 0 {
		t.Fatalf("overwrite: scope-exit fallback ReleaseValue(b) missing:\n%s", res.Code)
	}
}

// Defect 2: a function returning the planned storage on only one
// branch is not returning-tainted.
func TestCrossFunctionConditionalReturnGaps(t *testing.T) {
	src := []byte("package main\n\n" +
		"func get(flag bool) []byte {\n\tif flag {\n\t\treturn make([]byte, 4)\n\t}\n\treturn make([]byte, 4)\n}\n\n" +
		"func consume(p []byte) {\n\t_ = p[0]\n}\n\n" +
		"func launch() {\n\tc := get(false)\n\tconsume(c)\n}\n\n" +
		"func main() {\n\tlaunch()\n}\n")
	// AllocLine points at get's first make; the plan is conditional.
	// The allocation is a bare `return make(...)`, which bindPlan
	// never binds, so the plan is left untouched (no callee release).
	res := Transform(src, crossOpts(crossPlan(4, 10, "get", "consume")))
	if res.Plan.Mapped != 0 || countReleaseValue(string(res.Code), "p") != 0 {
		t.Fatalf("conditional return: want no callee release, got %+v\n%s", res.Plan, res.Code)
	}
}

// Defect 3: a call site inside a function literal must disqualify the
// position when it passes unrelated storage.
func TestCrossFunctionClosureCallSiteGaps(t *testing.T) {
	src := []byte("package main\n\n" +
		"func consume(p []byte) {\n\t_ = p[0]\n}\n\n" +
		"func launch() {\n\tb := make([]byte, 4)\n\tconsume(b)\n\tf := func() {\n\t\tc := make([]byte, 4)\n\t\tconsume(c)\n\t}\n\tf()\n}\n\n" +
		"func main() {\n\tlaunch()\n}\n")
	res := Transform(src, crossOpts(crossPlan(8, 4, "launch", "consume")))
	if res.Plan.Mapped != 0 || res.Plan.Ambiguous != 1 {
		t.Fatalf("closure call site: want gap, got %+v\n%s", res.Plan, res.Code)
	}
}

// Defect 4: a gapped cross plan keeps the scope-exit fallback in the
// allocating function.
func TestCrossFunctionGapKeepsScopeExitFallback(t *testing.T) {
	src := []byte("package main\n\n" +
		"func consume(p []byte) {\n\t_ = p[0]\n}\n\n" +
		"func launch() {\n\tb := make([]byte, 4)\n\tconsume(b)\n}\n\n" +
		"func other() {\n\tc := make([]byte, 4)\n\tconsume(c)\n}\n\n" +
		"func main() {\n\tlaunch()\n\tother()\n}\n")
	res := Transform(src, crossOpts(crossPlan(8, 4, "launch", "consume")))
	if res.Plan.Mapped != 0 || res.Plan.Ambiguous != 1 {
		t.Fatalf("two callers: want gap, got %+v\n%s", res.Plan, res.Code)
	}
	if countReleaseValue(string(res.Code), "b") == 0 {
		t.Fatalf("gapped plan lost scope-exit fallback ReleaseValue(b):\n%s", res.Code)
	}
}

// Defect: re-allocating the seed variable on a later line must not
// inherit the plan: only the planned line's allocation is exempt.
func TestCrossFunctionSeedReallocationGaps(t *testing.T) {
	src := []byte("package main\n\n" +
		"func consume(p []byte) {\n\t_ = p[0]\n}\n\n" +
		"func launch() {\n\tb := make([]byte, 4)\n\tb = make([]byte, 4)\n\tconsume(b)\n}\n\n" +
		"func main() {\n\tlaunch()\n}\n")
	res := Transform(src, crossOpts(crossPlan(8, 4, "launch", "consume")))
	if res.Plan.Mapped != 0 || res.Plan.Ambiguous != 1 {
		t.Fatalf("seed re-allocation: want gap, got %+v\n%s", res.Plan, res.Code)
	}
}

// Defect: a self-sustaining assignment cycle (x = y; y = x) never
// denotes the planned allocation.
func TestCrossFunctionAssignmentCycleGaps(t *testing.T) {
	src := []byte("package main\n\n" +
		"func consume(p []byte) {\n\t_ = p[0]\n}\n\n" +
		"func launch() {\n\tb := make([]byte, 4)\n\t_ = b[0]\n\tvar x, y []byte\n\tx = y\n\ty = x\n\tconsume(x)\n}\n\n" +
		"func main() {\n\tlaunch()\n}\n")
	res := Transform(src, crossOpts(crossPlan(8, 4, "launch", "consume")))
	if res.Plan.Mapped != 0 || res.Plan.Ambiguous != 1 {
		t.Fatalf("assignment cycle: want gap, got %+v\n%s", res.Plan, res.Code)
	}
}

// Defect: a self-sustaining return cycle (helper returns get, get
// returns helper) never denotes the planned allocation.
func TestCrossFunctionReturnCycleGaps(t *testing.T) {
	src := []byte("package main\n\n" +
		"func helper() []byte {\n\treturn get()\n}\n\n" +
		"func get() []byte {\n\tb := make([]byte, 4)\n\t_ = b[0]\n\treturn helper()\n}\n\n" +
		"func consume(p []byte) {\n\t_ = p[0]\n}\n\n" +
		"func launch() {\n\tc := get()\n\tconsume(c)\n}\n\n" +
		"func main() {\n\tlaunch()\n}\n")
	res := Transform(src, crossOpts(crossPlan(9, 15, "get", "consume")))
	if res.Plan.Mapped != 0 || countReleaseValue(string(res.Code), "p") != 0 {
		t.Fatalf("return cycle: want no callee release, got %+v\n%s", res.Plan, res.Code)
	}
}

// Positive control: a return-chain still binds after the fixpoint
// rewrite.
func TestCrossFunctionReturnChainStillBinds(t *testing.T) {
	src := []byte("package main\n\n" +
		"func build(n int) []byte {\n\tb := make([]byte, n)\n\treturn b\n}\n\n" +
		"func consume(p []byte) {\n\t_ = p[0]\n}\n\n" +
		"func launch(n int) {\n\tb := build(n)\n\tgo consume(b)\n}\n\n" +
		"func main() {\n\tlaunch(4)\n}\n")
	res := Transform(src, crossOpts(crossPlan(4, 9, "build", "consume")))
	if res.Plan.Mapped != 1 || res.Plan.Ambiguous != 0 {
		t.Fatalf("return chain: want mapped, got %+v\n%s", res.Plan, res.Code)
	}
	if countReleaseValue(string(res.Code), "p") != 1 || countReleaseValue(string(res.Code), "b") != 0 {
		t.Fatalf("return chain: want exactly one ReleaseValue(p) and no ReleaseValue(b):\n%s", res.Code)
	}
}
