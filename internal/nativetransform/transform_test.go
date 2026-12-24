package nativetransform

import (
	"strings"
	"testing"
)

// TestTransformBasicAllocation verifies that the transformer inserts
// allocation tracking calls after allocation statements.
func TestTransformBasicAllocation(t *testing.T) {
	src := []byte(`package test

func example() []byte {
	b := make([]byte, 128)
	return b
}
`)

	opts := DefaultOptions()
	result := Transform(src, opts)
	if len(result.Errors) > 0 {
		t.Fatalf("transform failed: %v", result.Errors)
	}

	code := string(result.Code)

	// Verify the allocation tracking call was inserted.
	if !strings.Contains(code, "__alloy_shadow.Allocate") {
		t.Errorf("expected allocation tracking call in output:\n%s", code)
	}

	// Verify the position string was included.
	if !strings.Contains(code, "Allocate(") {
		t.Errorf("expected Allocate call in output:\n%s", code)
	}
}

// TestTransformCompositeLiteral verifies that composite literals are tracked.
func TestTransformCompositeLiteral(t *testing.T) {
	src := []byte(`package test

func example() []byte {
	b := []byte{1, 2, 3}
	return b
}
`)

	opts := DefaultOptions()
	result := Transform(src, opts)
	if len(result.Errors) > 0 {
		t.Fatalf("transform failed: %v", result.Errors)
	}

	code := string(result.Code)

	// Verify the allocation tracking call was inserted.
	if !strings.Contains(code, "__alloy_shadow.Allocate") {
		t.Errorf("expected allocation tracking call in output:\n%s", code)
	}
}

// TestTransformMultipleAllocations verifies that multiple allocations are tracked.
func TestTransformMultipleAllocations(t *testing.T) {
	src := []byte(`package test

func example() {
	a := make([]byte, 64)
	b := make([]byte, 128)
	_ = a
	_ = b
}
`)

	opts := DefaultOptions()
	result := Transform(src, opts)
	if len(result.Errors) > 0 {
		t.Fatalf("transform failed: %v", result.Errors)
	}

	code := string(result.Code)

	// Count the allocation tracking calls.
	count := strings.Count(code, "__alloy_shadow.Allocate")
	if count < 2 {
		t.Errorf("expected at least 2 allocation tracking calls, got %d in:\n%s", count, code)
	}
}

// TestTransformTracksAllocationPosition verifies that position information is
// included in the generated tracking calls.
func TestTransformTracksAllocationPosition(t *testing.T) {
	src := []byte(`package test

func example() {
	b := make([]byte, 128)
	_ = b
}
`)

	opts := DefaultOptions()
	result := Transform(src, opts)
	if len(result.Errors) > 0 {
		t.Fatalf("transform failed: %v", result.Errors)
	}

	code := string(result.Code)

	// The site identity (first Allocate argument) is the canonical
	// file:line:col form — "4:7" for a source parsed without a file
	// name — while the event position (second argument) keeps the
	// legacy ":line" form (#118 B7).
	if !strings.Contains(code, `Allocate("4:7", ":4", b)`) {
		t.Errorf("expected canonical site identity in allocation call:\n%s", code)
	}
}

// TestTransformDoesNotPanicOnInvalidCode verifies that the transformer
// doesn't panic on invalid Go code.
func TestTransformDoesNotPanicOnInvalidCode(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("transform panicked on invalid code: %v", r)
		}
	}()

	src := []byte(`this is not valid Go code {{{`)

	opts := DefaultOptions()
	result := Transform(src, opts)

	// The transformer should return an error, not panic.
	if len(result.Errors) == 0 {
		t.Error("expected error for invalid source code, got none")
	}
}

// TestTransformNonAllocationAssignmentDoesNotInsertTracking verifies that
// assignment statements that don't contain allocations are not transformed.
func TestTransformNonAllocationAssignmentDoesNotInsertTracking(t *testing.T) {
	src := []byte(`package test

func example() {
	x := 10
	y := x + 5
	_ = y
}
`)

	opts := DefaultOptions()
	result := Transform(src, opts)
	if len(result.Errors) > 0 {
		t.Fatalf("transform failed: %v", result.Errors)
	}

	code := string(result.Code)

	// Should not contain allocation tracking.
	if strings.Contains(code, "__alloy_shadow.Allocate") {
		t.Errorf("did not expect allocation tracking for non-allocation assignment:\n%s", code)
	}
}
func TestTransformReportsUnsupportedConstructs(t *testing.T) {
	src := []byte(`package main

func work(c chan int) { c <- 1 }
func id(c chan int) chan int { return c }

func main() {
	c := make(chan int, 1)
	go work(id(c))
	select {
	case <-c:
	}
}
`)
	opts := DefaultOptions()
	opts.Filename = "x.go"
	res := Transform(src, opts)
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	if len(res.Unsupported) != 2 {
		t.Fatalf("want 2 unsupported constructs, got %v", res.Unsupported)
	}
}

func TestTransformStaticCoverage(t *testing.T) {
	src := []byte(`package main

func main() {
	b := make([]byte, 8)
	b[0] = 1
	_ = b[1]
	_ = make(map[string]int)
}
`)
	res := Transform(src, DefaultOptions())
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	if res.Stats.AllocSites != 2 || res.Stats.AllocInstrumented < 1 {
		t.Fatalf("unexpected alloc stats: %+v", res.Stats)
	}
	if res.Stats.AccessSites != 2 || res.Stats.AccessInstrumented < 1 {
		t.Fatalf("unexpected access stats: %+v", res.Stats)
	}
}

// TestNamedGoDeclineReasons: a go statement the lowering cannot make
// faithful is left untouched and reported with its specific reason, so it
// surfaces as a coverage gap rather than as untracked-but-silent execution.
func TestNamedGoDeclineReasons(t *testing.T) {
	cases := map[string]struct{ body, reason string }{
		"method":   {"var w worker\n\tgo w.run(c)", "not a plain function name"},
		"computed": {"go work(id(c))", "computed argument"},
		"value":    {"f := work\n\tgo f(c)", "not a top-level function of this package"},
		"plain":    {"go work(c)", ""},
	}
	for name, tc := range cases {
		src := "package main\n\ntype worker struct{}\n\nfunc (worker) run(c chan int) { c <- 1 }\nfunc id(c chan int) chan int { return c }\nfunc work(c chan int) { c <- 1 }\n\nfunc main() {\n\tc := make(chan int, 1)\n\t" + tc.body + "\n\t<-c\n}\n"
		res := Transform([]byte(src), DefaultOptions())
		if len(res.Errors) > 0 {
			t.Fatalf("%s: %v", name, res.Errors)
		}
		joined := strings.Join(res.Unsupported, "\n")
		if tc.reason == "" {
			if strings.Contains(joined, "go statement") || !strings.Contains(string(res.Code), "GoSpawn") {
				t.Errorf("%s: supported call was not lowered: %v", name, res.Unsupported)
			}
			continue
		}
		if !strings.Contains(joined, tc.reason) {
			t.Errorf("%s: want gap reason %q, got %v", name, tc.reason, res.Unsupported)
		}
	}
}

// CC-009: a channel operand containing a call is evaluated once, into a
// temporary shared by the tracker call and the statement.
func TestChannelOperandEvaluatedOnce(t *testing.T) {
	src := []byte(`package main

func pick() chan int { return nil }

func main() {
	pick() <- 1
	v := <-pick()
	_ = v
	close(pick())
}
`)
	res := Transform(src, DefaultOptions())
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	code := string(res.Code)
	if n := strings.Count(code, "pick()") - 1; n != 3 { // minus the declaration
		t.Errorf("want 3 evaluations of pick() (one per statement), got %d:\n%s", n, code)
	}
}

// RWMutex read locks use their own event kinds.
func TestRWMutexReadEvents(t *testing.T) {
	src := []byte(`package main

import "sync"

var mu sync.RWMutex

func main() {
	mu.RLock()
	mu.RUnlock()
	mu.Lock()
	mu.Unlock()
}
`)
	res := Transform(src, DefaultOptions())
	code := string(res.Code)
	for _, want := range []string{"SyncRAcquire(&mu", "SyncRRelease(&mu", "SyncAcquire(&mu", "SyncRelease(&mu"} {
		if !strings.Contains(code, want) {
			t.Errorf("missing %s in:\n%s", want, code)
		}
	}
}

// ARCH-001(b): two allocation statements on one line must not share a plan.
func TestPlanBindsByColumn(t *testing.T) {
	src := []byte("package main\n\nfunc main() {\n\ta := make([]byte, 8); b := make([]byte, 9)\n\t_, _ = a, b\n\t_ = 1\n}\n")
	opts := DefaultOptions()
	opts.Filename = "m.go"
	opts.Plan = []PlannedRelease{{File: "m.go", AllocLine: 4, AllocCol: 30, ReleaseLine: 6, AllocFunc: "main", ReleaseFunc: "main", Site: "s"}}
	res := Transform(src, opts)
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	if res.Plan.Mapped != 1 || res.Plan.Ambiguous != 0 {
		t.Fatalf("want exactly one mapped plan, got %+v\n%s", res.Plan, res.Code)
	}
	if strings.Contains(string(res.Code), `ReleaseValue(a, "m.go:6")`) || !strings.Contains(string(res.Code), `ReleaseValue(b, "m.go:6")`) {
		t.Fatalf("plan bound to the wrong allocation:\n%s", res.Code)
	}
}

// #118 B7: two makes in one tuple assignment on one line get distinct
// tracker site identities (the allocation expressions' columns), so
// the tracker never conflates their generations.
func TestTupleAllocationsGetDistinctSiteIdentities(t *testing.T) {
	src := []byte("package main\n\nfunc main() {\n\ta, b := make([]byte, 8), make([]byte, 9)\n\t_, _ = a, b\n}\n")
	opts := DefaultOptions()
	opts.Filename = "m.go"
	res := Transform(src, opts)
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	code := string(res.Code)
	ids := []string{}
	for _, line := range strings.Split(code, "\n") {
		if i := strings.Index(line, `Allocate("`); i >= 0 {
			end := strings.Index(line[i+len(`Allocate("`):], `"`)
			ids = append(ids, line[i+len(`Allocate("`):i+len(`Allocate("`)+end])
		}
	}
	if len(ids) != 2 || ids[0] == ids[1] {
		t.Fatalf("site identities = %v, want two distinct file:line:col identities", ids)
	}
}

// A region plan on a var declaration emits MapRegion keyed by the
// same site identity Allocate registers, as in the AssignStmt path.
func TestVarDeclRegionEmitsMapRegionWithSiteIdentity(t *testing.T) {
	src := []byte("package main\n\nfunc main() {\n\tvar a = make([]byte, 8)\n\t_, _ = a, a\n\t_ = 1\n}\n")
	opts := DefaultOptions()
	opts.Filename = "m.go"
	opts.Plan = []PlannedRelease{{File: "m.go", AllocLine: 4, AllocCol: 10, ReleaseLine: 6, AllocFunc: "main", ReleaseFunc: "main", Site: "s", Region: "region1"}}
	res := Transform(src, opts)
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	code := string(res.Code)
	if !strings.Contains(code, `MapRegion("m.go:4:10", "region1")`) || !strings.Contains(code, `Allocate("m.go:4:10"`) {
		t.Fatalf("var decl region must be keyed by the allocation-expression site:\n%s", code)
	}
}

// One plan with an unknown column on a line with two allocation
// statements cannot be told apart: both bindings fail closed.
func TestBindPlanUnknownColumnSeveralAllocationsFailsClosed(t *testing.T) {
	src := []byte("package main\n\nfunc main() {\n\ta := make([]byte, 8); b := make([]byte, 9)\n\t_, _ = a, b\n\t_ = 1\n}\n")
	opts := DefaultOptions()
	opts.Filename = "m.go"
	opts.Plan = []PlannedRelease{{File: "m.go", AllocLine: 4, AllocCol: 0, ReleaseLine: 6, AllocFunc: "main", ReleaseFunc: "main", Site: "s"}}
	res := Transform(src, opts)
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	if res.Plan.Ambiguous != 1 || res.Plan.Mapped != 0 {
		t.Fatalf("want one ambiguous, unmapped plan, got %+v\n%s", res.Plan, res.Code)
	}
	if strings.Contains(string(res.Code), `ReleaseValue(a, "m.go:6")`) || strings.Contains(string(res.Code), `ReleaseValue(b, "m.go:6")`) {
		t.Fatalf("unknown-column plan must not bind to either allocation:\n%s", res.Code)
	}
}

// A third allocation on the same line must not rebind a plan that
// already proved ambiguous on the second.
func TestBindPlanUnknownColumnThirdAllocationFailsClosed(t *testing.T) {
	src := []byte("package main\n\nfunc main() {\n\ta := make([]byte, 8); b := make([]byte, 9); c := make([]byte, 7)\n\t_, _, _ = a, b, c\n\t_ = 1\n}\n")
	opts := DefaultOptions()
	opts.Filename = "m.go"
	opts.Plan = []PlannedRelease{{File: "m.go", AllocLine: 4, AllocCol: 0, ReleaseLine: 6, AllocFunc: "main", ReleaseFunc: "main", Site: "s"}}
	res := Transform(src, opts)
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	if res.Plan.Ambiguous != 1 || res.Plan.Mapped != 0 {
		t.Fatalf("want one ambiguous, unmapped plan, got %+v\n%s", res.Plan, res.Code)
	}
	if strings.Contains(string(res.Code), `ReleaseValue(c, "m.go:6")`) {
		t.Fatalf("third allocation must not rebind the ambiguous plan:\n%s", res.Code)
	}
}

// CC-007/CC-008: an unmodelled synchronization primitive is a visible gap.
func TestUnmodelledSyncIsReported(t *testing.T) {
	src := []byte(`package main

import (
	"sync"
	"sync/atomic"
)

var once sync.Once
var n int32

func main() {
	once.Do(func() {})
	atomic.AddInt32(&n, 1)
}
`)
	res := Transform(src, DefaultOptions())
	got := strings.Join(res.Unsupported, "\n")
	for _, want := range []string{"sync.Once", "sync/atomic"} {
		if !strings.Contains(got, want) {
			t.Errorf("no gap for %s: %v", want, res.Unsupported)
		}
	}
}

// N-3: in a tuple define each plan binds to its own operand.
func TestPlanBindsTupleByColumn(t *testing.T) {
	src := []byte("package main\n\nfunc main() {\n\ta, b := make([]byte, 8), make([]byte, 9)\n\t_, _ = a, b\n\t_ = 1\n}\n")
	opts := DefaultOptions()
	opts.Filename = "m.go"
	opts.Plan = []PlannedRelease{{File: "m.go", AllocLine: 4, AllocCol: 32, ReleaseLine: 6, AllocFunc: "main", ReleaseFunc: "main", Site: "s"}}
	res := Transform(src, opts)
	if res.Plan.Mapped != 1 {
		t.Fatalf("want one mapped plan, got %+v\n%s", res.Plan, res.Code)
	}
	if strings.Contains(string(res.Code), `ReleaseValue(a, "m.go:6")`) || !strings.Contains(string(res.Code), `ReleaseValue(b, "m.go:6")`) {
		t.Fatalf("plan bound to the wrong operand:\n%s", res.Code)
	}
}

// N-1: a receive in any expression position is instrumented, so the
// per-channel receive counter cannot fall out of step with the program.
func TestEveryReceiveFormInstrumented(t *testing.T) {
	src := []byte(`package main

func use(int) int { return 0 }

func f(ch chan int, ps chan int) int {
	if <-ch > 0 {
		return 1
	}
	x := 1 + <-ch
	use(<-ch)
	v, ok := <-ch
	_, _ = v, ok
	for range ps {
		break
	}
	for range mk() {
		break
	}
	select {
	case y := <-ch:
		_ = y
	}
	return x + <-ch
}

func mk() chan int { return nil }

func main() {}
`)
	res := Transform(src, DefaultOptions())
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	code := string(res.Code)
	for _, want := range []string{"nativeshadow.Recv2(", "ChanRecv(ps", "ChanRecv(__alloy_ch"} {
		if !strings.Contains(code, want) {
			t.Errorf("missing %s:\n%s", want, code)
		}
	}
	if n := strings.Count(code, "nativeshadow.Recv("); n != 4 {
		t.Errorf("want 4 wrapped receive expressions, got %d:\n%s", n, code)
	}
}
