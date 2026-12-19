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
	
	// The position string should be included (format is :line for parsed sources).
	if !strings.Contains(code, `Allocate(":`) {
		t.Errorf("expected position string in allocation call:\n%s", code)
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
		"value":    {"f := work\n\tgo f(c)", "not a top-level function of this file"},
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
