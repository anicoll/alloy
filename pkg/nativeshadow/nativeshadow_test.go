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

// Storage the tracker never saw allocated has an unknown lifetime: using or
// releasing it is a gap, which keeps the run incomplete, and no violation.
func TestUnknownStorageIsAGap(t *testing.T) {
	type pair struct{ a, b int }
	for name, c := range map[string]struct {
		value any
		gap   bool
	}{
		"slice":        {make([]byte, 16), true},
		"pointer":      {new(pair), true},
		"map":          {map[int]int{1: 1}, true},
		"struct":       {pair{1, 2}, false},
		"array":        {[2]int{1, 2}, false},
		"string":       {"abc", false},
		"scalar":       {1, false},
		"nil_slice":    {[]byte(nil), false},
		"empty_struct": {&struct{}{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			for op, use := range map[string]func(*Tracker){
				"load":    func(tr *Tracker) { tr.LoadValue(c.value, "test.go:10") },
				"store":   func(tr *Tracker) { tr.StoreValue(c.value, "test.go:10") },
				"release": func(tr *Tracker) { tr.ReleaseValue(c.value, "test.go:10") },
			} {
				tr := NewTracker()
				use(tr)
				if v := tr.Violations(); len(v) != 0 {
					t.Errorf("%s: violations %v", op, v)
				}
				if got := len(tr.Gaps()) > 0; got != c.gap {
					t.Errorf("%s: gaps %q, want a gap: %v", op, tr.Gaps(), c.gap)
				}
			}
		})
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

// Lookups go through an index by address; the latest allocation that contains
// the range wins, whatever its size.
func TestRegistryIndexFindsContainingStorage(t *testing.T) {
	r := NewRegistry()
	big := make([]byte, 1<<20)
	small := make([]byte, 3<<pageBits)
	inner := r.Allocate("inner", "", big[5000:5010])
	bigID := r.Allocate("big", "", big)
	smallID := r.Allocate("small", "", small)
	for _, c := range []struct {
		value []byte
		want  *identity
	}{
		{big[5001:5004], bigID},
		{big[len(big)-1:], bigID},
		{big[5000:5010], inner}, // the exact base
		{small[2<<pageBits:], smallID},
		{small[len(small)-1:], smallID},
		{make([]byte, 10), nil},
	} {
		if got := r.Lookup(c.value); got != c.want {
			t.Errorf("got %+v, want %+v", got, c.want)
		}
	}
}
