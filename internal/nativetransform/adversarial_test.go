package nativetransform

import (
	"strings"
	"testing"
)

// TestTransformAdversarialCase tests that a package variable is tracked, and
// that the end of the function that allocates its storage releases nothing: the
// variable still holds it, so the later read is correct.
func TestTransformAdversarialCase(t *testing.T) {
	src := []byte(`package main

import "fmt"

var globalBuf []byte

func allocate() {
	globalBuf = make([]byte, 128)
	globalBuf[0] = 42
}

func accessAfterReturn() {
	if globalBuf != nil {
		fmt.Println("Accessing buffer after return:", globalBuf[0])
	}
}

func main() {
	allocate()
	accessAfterReturn()
}
`)

	opts := DefaultOptions()
	result := Transform(src, opts)
	if len(result.Errors) > 0 {
		t.Fatalf("transform failed: %v", result.Errors)
	}

	code := string(result.Code)
	t.Logf("Generated code:\n%s", code)

	// Verify the generated code has the necessary tracking calls.
	if !strings.Contains(code, "__alloy_shadow.Allocate") {
		t.Errorf("expected Allocate call in generated code")
	}

	if !strings.Contains(code, "__alloy_shadow.LoadValue") {
		t.Errorf("expected LoadValue call in generated code")
	}

	if !strings.Contains(code, "__alloy_shadow.StoreValue") {
		t.Errorf("expected StoreValue call in generated code")
	}

	if !strings.Contains(code, "__alloy_shadow.Unplaced") || strings.Contains(code, "__alloy_shadow.ReleaseValue") {
		t.Errorf("expected an Unplaced call and no ReleaseValue call in generated code")
	}

	// The generated code should track globalBuf as a tracked variable.
	if !strings.Contains(code, "globalBuf") {
		t.Errorf("expected globalBuf to be tracked in generated code")
	}
}
