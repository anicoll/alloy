package nativeshadow

import (
	"sync"
	"testing"
)

func hbViolation(tr *Tracker, code string) bool {
	for _, v := range tr.Violations() {
		if v.Code == code {
			return true
		}
	}
	return false
}

// A release ordered after a child's access by WaitGroup is safe.
func TestReleaseOrderedByWaitGroup(t *testing.T) {
	tr := NewTracker()
	buf := make([]byte, 64)
	tr.Allocate("s", "a.go:1", buf)
	var wg sync.WaitGroup
	wg.Add(1)
	tok := tr.GoSpawn()
	go func() {
		defer wg.Done()
		tr.GoStart(tok)
		tr.LoadValue(buf, "a.go:5")
		tr.SyncRelease(&wg, "a.go:6")
	}()
	wg.Wait()
	tr.SyncAcquire(&wg, "a.go:8")
	tr.ReleaseValue(buf, "a.go:9")
	if hbViolation(tr, "unsynchronized_release") {
		t.Fatalf("unexpected violation: %+v", tr.Violations())
	}
}

// Without a synchronization edge the release is unordered with the access.
func TestReleaseUnorderedWithoutSync(t *testing.T) {
	tr := NewTracker()
	buf := make([]byte, 64)
	tr.Allocate("s", "a.go:1", buf)
	done := make(chan struct{})
	tok := tr.GoSpawn()
	go func() {
		tr.GoStart(tok)
		tr.LoadValue(buf, "a.go:5")
		close(done)
	}()
	<-done // real sync the shadow runtime was not told about
	tr.ReleaseValue(buf, "a.go:9")
	if !hbViolation(tr, "unsynchronized_release") {
		t.Fatalf("expected unsynchronized_release, got %+v", tr.Violations())
	}
}

func TestFinishReportsOutstandingRelease(t *testing.T) {
	tr := NewTracker()
	kept := make([]byte, 32)
	freed := make([]byte, 32)
	tr.Allocate("s1", "a.go:1", kept)
	tr.Allocate("s2", "a.go:2", freed)
	tr.ReleaseValue(freed, "a.go:3")
	tr.Finish()
	tr.Finish() // idempotent
	n := 0
	for _, v := range tr.Violations() {
		if v.Code == "outstanding_release" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("want exactly 1 outstanding_release, got %d: %+v", n, tr.Violations())
	}
}

// Re-registering already tracked storage must not resurrect a released
// identity (stale identity / generation safety).
func TestReallocateDoesNotResurrectReleased(t *testing.T) {
	tr := NewTracker()
	buf := make([]byte, 32)
	tr.Allocate("s", "a.go:1", buf)
	tr.ReleaseValue(buf, "a.go:2")
	tr.Allocate("s", "a.go:3", buf)
	tr.LoadValue(buf, "a.go:4")
	if !hbViolation(tr, "use_after_free") {
		t.Fatalf("expected use_after_free after re-registration, got %+v", tr.Violations())
	}
}
