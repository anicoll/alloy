package main

import (
	"fmt"
	"github.com/anicoll/alloy/pkg/nativeshadow"
)

// TestUseAfterFreeDirectly tests that the nativeshadow API correctly detects
// use-after-free violations when the API is used directly.
func main() {
	tr := nativeshadow.NewTracker()
	
	// Allocate a buffer
	buf := make([]byte, 128)
	tr.Allocate("test.site", "test.go:10", buf)
	
	// Access while live - should not violate
	tr.LoadValue(buf, "test.go:13")
	
	// Release the buffer
	tr.ReleaseValue(buf, "test.go:16")
	
	// Access after release - should violate
	tr.LoadValue(buf, "test.go:19")
	
	// Print results
	violations := tr.Violations()
	fmt.Printf("Violations found: %d\n", len(violations))
	for _, v := range violations {
		fmt.Printf("  - %s: %s\n", v.Code, v.Message)
	}
	
	if len(violations) == 0 {
		fmt.Println("ERROR: Expected at least one violation!")
		panic("no violations detected")
	}
	
	fmt.Println("\n✓ Violation detected successfully!")
}