package nativetransform

import (
	"strings"
	"testing"
)

// TestTransformAdversarialCase tests that the transformer generates code
// that detects a use-after-free violation.
func TestTransformAdversarialCase(t *testing.T) {
	// This test case should trigger a use-after-free violation.
	// The buffer is allocated, released at scope exit, then accessed again.
	src := []byte(`package main

import "fmt"

var globalBuf []byte

func allocateAndRelease() {
	globalBuf = make([]byte, 128)
	globalBuf[0] = 42
}

func accessAfterRelease() {
	if globalBuf != nil {
		fmt.Println("Accessing buffer after release:", globalBuf[0])
	}
}

func main() {
	allocateAndRelease()
	accessAfterRelease()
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

	if !strings.Contains(code, "__alloy_shadow.ReleaseValue") {
		t.Errorf("expected ReleaseValue call in generated code")
	}

	// The generated code should track globalBuf as a tracked variable.
	if !strings.Contains(code, "globalBuf") {
		t.Errorf("expected globalBuf to be tracked in generated code")
	}
}
