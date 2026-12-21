package nativetransform

import (
	"strings"
	"testing"
)

// TestGeneratedCodeStructure verifies the transformer generates correct code structure
func TestGeneratedCodeStructure(t *testing.T) {
	src := []byte(`package test

func example() {
	b := make([]byte, 128)
	b[0] = 42
	_ = b[0]
}
`)

	opts := DefaultOptions()
	result := Transform(src, opts)
	if len(result.Errors) > 0 {
		t.Fatalf("transform failed: %v", result.Errors)
	}

	code := string(result.Code)

	// The generated code should have a tracker declaration.
	if !strings.Contains(code, "var __alloy_shadow = nativeshadow.NewTracker()") {
		t.Errorf("expected tracker declaration in output:\n%s", code)
	}

	// The generated code should have an allocation tracking call.
	if !strings.Contains(code, "__alloy_shadow.Allocate") {
		t.Errorf("expected allocation tracking call in output:\n%s", code)
	}

	// The generated code should have an import for the nativeshadow package.
	if !strings.Contains(code, `"github.com/anicoll/alloy/pkg/nativeshadow"`) {
		t.Errorf("expected nativeshadow import in output:\n%s", code)
	}
}
