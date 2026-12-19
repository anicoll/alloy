package nativeshadow

import (
	"testing"
)

// TestUseAfterFreeDetection pins the detection of access after logical release.
func TestUseAfterFreeDetection(t *testing.T) {
	tr := NewTracker()
	data := make([]byte, 128)

	// Allocate and register the storage.
	tr.Allocate("test.site", "test.go:10", data)

	// Access while live: should not violate.
	tr.LoadValue(data, "test.go:12")

	// Release the storage.
	tr.ReleaseValue(data, "test.go:14")

	// Access after release: should violate.
	tr.LoadValue(data, "test.go:16")

	violations := tr.Violations()
	if len(violations) == 0 {
		t.Fatal("expected violation for access after release")
	}

	found := false
	for _, v := range violations {
		if v.Code == "use_after_free" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected use_after_free violation, got %v", violations)
	}
}

// TestDuplicateReleaseDetection pins the detection of duplicate release.
func TestDuplicateReleaseDetection(t *testing.T) {
	tr := NewTracker()
	data := make([]byte, 64)

	// Allocate and register the storage.
	tr.Allocate("test.site", "test.go:10", data)

	// Release once: should not violate.
	tr.ReleaseValue(data, "test.go:12")

	// Release again: should violate.
	tr.ReleaseValue(data, "test.go:14")

	violations := tr.Violations()
	if len(violations) == 0 {
		t.Fatal("expected violation for duplicate release")
	}

	found := false
	for _, v := range violations {
		if v.Code == "double_release" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected double_release violation, got %v", violations)
	}
}

// TestUnknownReleaseDetection pins the detection of release of untracked object.
func TestUnknownReleaseDetection(t *testing.T) {
	tr := NewTracker()
	untracked := make([]byte, 32)

	// Release without allocating: should violate.
	tr.ReleaseValue(untracked, "test.go:10")

	violations := tr.Violations()
	if len(violations) == 0 {
		t.Fatal("expected violation for unknown release")
	}

	found := false
	for _, v := range violations {
		if v.Code == "unknown_release" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected unknown_release violation, got %v", violations)
	}
}

// TestUnknownAccessDetection pins the detection of access to untracked object.
func TestUnknownAccessDetection(t *testing.T) {
	tr := NewTracker()
	untracked := make([]byte, 16)

	// Access without allocating: should violate.
	tr.LoadValue(untracked, "test.go:10")

	violations := tr.Violations()
	if len(violations) == 0 {
		t.Fatal("expected violation for unknown access")
	}

	found := false
	for _, v := range violations {
		if v.Code == "unknown_access" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected unknown_access violation, got %v", violations)
	}
}

// TestSubsliceIdentityPreservation pins that subslices share the same identity.
func TestSubsliceIdentityPreservation(t *testing.T) {
	tr := NewTracker()
	base := make([]byte, 256)

	// Allocate and register the base storage.
	tr.Allocate("test.site", "test.go:10", base)

	// Create subslices.
	sub1 := base[:128]
	sub2 := base[128:]

	// Access through subslices: should not violate (same identity).
	tr.LoadValue(sub1, "test.go:14")
	tr.LoadValue(sub2, "test.go:15")

	// Release the base storage.
	tr.ReleaseValue(base, "test.go:17")

	// Access through subslice after release: should violate.
	tr.LoadValue(sub1, "test.go:19")

	violations := tr.Violations()
	if len(violations) == 0 {
		t.Fatal("expected violation for access after release through subslice")
	}

	found := false
	for _, v := range violations {
		if v.Code == "use_after_free" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected use_after_free violation, got %v", violations)
	}
}

// TestConcurrentAccessDetection pins that concurrent access is detected.
func TestConcurrentAccessDetection(t *testing.T) {
	tr := NewTracker()
	data := make([]byte, 64)

	// Allocate and register the storage.
	tr.Allocate("test.site", "test.go:10", data)

	// Release the storage.
	tr.ReleaseValue(data, "test.go:12")

	// Concurrent access: should violate.
	done := make(chan bool)
	go func() {
		tr.LoadValue(data, "test.go:14")
		done <- true
	}()
	<-done

	violations := tr.Violations()
	if len(violations) == 0 {
		t.Fatal("expected violation for concurrent access after release")
	}
}

// TestReportCoverage pins that the report includes coverage information.
func TestReportCoverage(t *testing.T) {
	tr := NewTracker()
	data := make([]byte, 32)

	tr.Allocate("test.site", "test.go:10", data)
	tr.LoadValue(data, "test.go:12")
	tr.ReleaseValue(data, "test.go:14")

	report := tr.Report()
	if report.Coverage.AllocationSites == 0 {
		t.Fatal("expected allocation sites in coverage")
	}
	if report.Coverage.Accesses == 0 {
		t.Fatal("expected accesses in coverage")
	}
	if report.Coverage.Releases == 0 {
		t.Fatal("expected releases in coverage")
	}
}
