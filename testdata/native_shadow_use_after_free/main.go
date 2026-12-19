package main

import (
	"fmt"
	"github.com/anicoll/alloy/pkg/nativeshadow"
)

func main() {
	// Create a tracker
	tracker := nativeshadow.NewTracker()
	
	// Allocate a buffer
	buf := make([]byte, 128)
	tracker.Allocate("test.site", "test.go:12", buf)
	
	// Access it while live
	tracker.LoadValue(buf, "test.go:15")
	
	// Release it
	tracker.ReleaseValue(buf, "test.go:18")
	
	// Try to access it again (should trigger use_after_free violation)
	tracker.LoadValue(buf, "test.go:21")
	
	// Print the report
	report := tracker.Report()
	fmt.Printf("Sound: %v\n", report.Sound)
	for _, v := range report.Violations {
		fmt.Printf("Violation: %s\n", v.Code)
	}
	if len(report.Violations) > 0 {
		panic("violations found")
	}
}