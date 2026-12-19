package nativeshadow

import "testing"

// These benchmarks measure the per-call cost of the tracker separately from
// any verification result: the observer effect added to each instrumented
// access, allocation and release.

func BenchmarkLoadValue(b *testing.B) {
	tr := NewTracker()
	buf := make([]byte, 4096)
	tr.Allocate("s", "a.go:1", buf)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tr.LoadValue(buf[i%4096:], "a.go:2")
	}
}

func BenchmarkAllocateRelease(b *testing.B) {
	tr := NewTracker()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		buf := make([]byte, 64)
		tr.Allocate("s", "a.go:1", buf)
		tr.ReleaseValue(buf, "a.go:2")
	}
}

func BenchmarkSyncPair(b *testing.B) {
	tr := NewTracker()
	var key int
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tr.SyncRelease(&key, "a.go:1")
		tr.SyncAcquire(&key, "a.go:2")
	}
}
