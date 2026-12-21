package nativetransform

import (
	"os"
	"testing"
)

// TestDumpGeneratedCode dumps the generated code for the adversarial test case
// so we can see exactly what is emitted.
func TestDumpGeneratedCode(t *testing.T) {
	src := []byte(`package main

import (
	"fmt"
)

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

	if err := os.WriteFile("/tmp/generated_code.go", result.Code, 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
	t.Logf("Generated code written to /tmp/generated_code.go")
}
