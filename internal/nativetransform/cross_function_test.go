package nativetransform

import (
	"strings"
	"testing"
)

// #117 B4: a plan whose release lies in a callee is placed there, on
// the callee parameter that receives the allocated variable, instead
// of being gapped as cross-function.
func TestCrossFunctionPlanPlacedInCallee(t *testing.T) {
	for _, call := range []string{"consume(b)", "go consume(b)"} {
		src := []byte("package main\n\n" +
			"func consume(p []byte) {\n\t_ = p[0]\n}\n\n" +
			"func launch() {\n\tb := make([]byte, 4)\n\tb[0] = 1\n\t" + call + "\n}\n\n" +
			"func main() {\n\tlaunch()\n}\n")
		opts := DefaultOptions()
		opts.Filename = "main.go"
		opts.Plan = []PlannedRelease{{
			File: "main.go", AllocLine: 8, ReleaseLine: 4,
			AllocFunc: "example.com/pkg.launch", ReleaseFunc: "example.com/pkg.consume", Site: "s",
		}}
		res := Transform(src, opts)
		if len(res.Errors) > 0 {
			t.Fatal(res.Errors)
		}
		if res.Plan.Mapped != 1 || res.Plan.Ambiguous != 0 {
			t.Fatalf("%s: want one mapped plan, got %+v\n%s", call, res.Plan, res.Code)
		}
		if !strings.Contains(string(res.Code), `ReleaseValue(p, "main.go:4")`) {
			t.Fatalf("%s: release not placed on callee parameter:\n%s", call, res.Code)
		}
		if strings.Contains(string(res.Code), "ReleaseValue(b,") {
			t.Fatalf("%s: caller still releases b at scope exit:\n%s", call, res.Code)
		}
	}
}

// A callee parameter that receives different variables at different
// call sites cannot be given a static release: it must stay a gap.
func TestCrossFunctionPlanAmbiguousCallerIsGap(t *testing.T) {
	src := []byte("package main\n\n" +
		"func consume(p []byte) {\n\t_ = p[0]\n}\n\n" +
		"func launch() {\n\tb := make([]byte, 4)\n\tconsume(b)\n}\n\n" +
		"func other() {\n\tc := make([]byte, 4)\n\tconsume(c)\n}\n\n" +
		"func main() {\n\tlaunch()\n\tother()\n}\n")
	opts := DefaultOptions()
	opts.Filename = "main.go"
	opts.Plan = []PlannedRelease{{
		File: "main.go", AllocLine: 8, ReleaseLine: 4,
		AllocFunc: "example.com/pkg.launch", ReleaseFunc: "example.com/pkg.consume", Site: "s",
	}}
	res := Transform(src, opts)
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	if res.Plan.Mapped != 0 || res.Plan.Ambiguous != 1 {
		t.Fatalf("want one ambiguous gap, got %+v\n%s", res.Plan, res.Code)
	}
}
