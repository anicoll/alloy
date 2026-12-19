package nativeshadow

import (
	"strings"
	"testing"
)

func newSlotValue(tr *Tracker, site string, n int) []byte {
	b := make([]byte, n)
	tr.Allocate(site, site, b)
	return b
}

// Replacing a slot's value creates a new entry generation; the stored value
// is owned by the slot (not outstanding at exit) and the replaced one is
// left to the collector, still readable through surviving readers.
func TestSlotReplaceTracksGenerationsAndOwnership(t *testing.T) {
	tr := NewTracker()
	a := newSlotValue(tr, "a", 8)
	tr.SlotReplace("c.slots", 3, nil, a, "x.go:1", false)
	b := newSlotValue(tr, "b", 8)
	tr.SlotReplace("c.slots", 3, a, b, "x.go:2", false)
	tr.SlotReplace("c.slots", 4, nil, newSlotValue(tr, "other", 4), "x.go:3", false)

	if got := strings.Join(eventKinds(tr), " "); got != "alloc entry_create alloc entry_replace alloc entry_create" {
		t.Fatalf("events: %s", got)
	}
	if tr.SlotGeneration("c.slots", 3) != 2 || tr.SlotGeneration("c.slots", 4) != 1 {
		t.Errorf("slots must have independent generations: %d %d", tr.SlotGeneration("c.slots", 3), tr.SlotGeneration("c.slots", 4))
	}
	tr.LoadValue(a, "x.go:4") // surviving reader of the replaced value: legal, nothing retired it
	tr.Finish()
	if v := violationCodes(tr); len(v) != 0 {
		t.Fatalf("slot-owned and replaced values are not outstanding: %v", v)
	}
}

// A plan that retires the previous value on replacement is a claim that no
// reader survives. When a reader does, the access through it is reported.
func TestSlotRetirementCatchesSurvivingReader(t *testing.T) {
	tr := NewTracker()
	a := newSlotValue(tr, "a", 8)
	tr.SlotReplace("c.slots", 0, nil, a, "x.go:1", true)
	reader := a // a header read out of the slot before the replacement
	b := newSlotValue(tr, "b", 8)
	tr.SlotReplace("c.slots", 0, a, b, "x.go:2", true)
	if !containsStr(eventKinds(tr), "entry_retire") {
		t.Fatalf("the plan's retirement must be an event: %v", eventKinds(tr))
	}
	tr.LoadValue(reader, "x.go:3")
	if got := violationCodes(tr); !containsStr(got, "use_after_free") {
		t.Fatalf("a read through a surviving reader after retirement must be caught: %v", got)
	}
}

// Replacing with a value that lives in the previous storage is a reuse;
// nothing is retired and the entry generation still advances.
func TestSlotReuseIsObservedFromAddresses(t *testing.T) {
	tr := NewTracker()
	a := newSlotValue(tr, "a", 8)
	tr.SlotReplace("c.slots", 0, nil, a, "x.go:1", false)
	tr.SlotReplace("c.slots", 0, a, a[:4], "x.go:2", true)
	got := eventKinds(tr)
	if !containsStr(got, "entry_reuse") || containsStr(got, "entry_retire") {
		t.Fatalf("storing into the previous storage is a reuse and must not retire it: %v", got)
	}
	if tr.SlotGeneration("c.slots", 0) != 2 {
		t.Errorf("generation: %d", tr.SlotGeneration("c.slots", 0))
	}
	tr.LoadValue(a, "x.go:3")
	if v := violationCodes(tr); len(v) != 0 {
		t.Fatalf("reused storage stays accessible: %v", v)
	}
}

// Evicting a slot (storing nil) is an event with no new value; the evicted
// value may be retired by the plan and a double retirement is a violation.
func TestSlotEvictionAndDoubleRetirement(t *testing.T) {
	tr := NewTracker()
	a := newSlotValue(tr, "a", 8)
	tr.SlotReplace("c.slots", 0, nil, a, "x.go:1", false)
	tr.SlotReplace("c.slots", 0, a, nil, "x.go:2", true)
	if !containsStr(eventKinds(tr), "entry_evict") || !containsStr(eventKinds(tr), "entry_retire") {
		t.Fatalf("eviction with a retirement claim: %v", eventKinds(tr))
	}
	tr.ReleaseValue(a, "x.go:3")
	if !containsStr(violationCodes(tr), "double_release") {
		t.Fatalf("retiring and releasing the same value is a double release: %v", violationCodes(tr))
	}
}

// Reading a slot is an event that names the dynamic entry generation.
func TestSlotReadNamesGeneration(t *testing.T) {
	tr := NewTracker()
	a := newSlotValue(tr, "a", 8)
	tr.SlotReplace("c.slots", 7, nil, a, "x.go:1", false)
	tr.SlotRead("c.slots", 7, a, "x.go:2")
	evs := tr.Events()
	last := evs[len(evs)-1]
	if last.Kind != "entry_read" || !strings.Contains(last.Detail, "c.slots[7] gen 1") {
		t.Fatalf("read event: %+v", last)
	}
}
