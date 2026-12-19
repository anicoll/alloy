package nativeshadow

import (
	"strings"
	"testing"
)

func eventKinds(tr *Tracker) []string {
	var out []string
	for _, e := range tr.Events() {
		out = append(out, e.Kind)
	}
	return out
}

func violationCodes(tr *Tracker) []string {
	var out []string
	for _, v := range tr.Violations() {
		out = append(out, v.Code)
	}
	return out
}

func containsStr(list []string, want string) bool {
	for _, x := range list {
		if x == want {
			return true
		}
	}
	return false
}

// An append within capacity keeps the generation; growing beyond it makes a
// new one and supersedes (does not release) the old one, which surviving
// headers may keep using without any violation.
func TestAppendObservesInPlaceAndReplacement(t *testing.T) {
	tr := NewTracker()
	s := make([]byte, 1, 2)
	tr.Allocate("s", "a.go:1", s)
	before := s
	s = append(s, 1) // fits
	tr.ObserveAppend(before, s, "", "a.go:2", true)
	before = s
	s = append(s, 2) // grows
	tr.ObserveAppend(before, s, "", "a.go:3", true)

	if got := strings.Join(eventKinds(tr), " "); got != "alloc append_in_place append_grow generation_replace" {
		t.Fatalf("event order: %s", got)
	}
	tr.LoadValue(before, "a.go:4") // surviving header for the old generation
	tr.LoadValue(s, "a.go:5")
	if len(tr.Violations()) != 0 {
		t.Fatalf("a superseded generation is still legitimately reachable: %v", violationCodes(tr))
	}
	ev := tr.Events()
	if rep := ev[3]; !strings.Contains(rep.Detail, "replaces #1") || rep.ObjectID != 2 {
		t.Fatalf("generation_replace must name the generation it replaced: %+v", rep)
	}
	tr.ReleaseValue(s, "a.go:6")
	tr.Finish()
	if containsStr(violationCodes(tr), "outstanding_release") {
		t.Fatalf("a superseded generation must not be an outstanding release: %v", violationCodes(tr))
	}
}

// A plan that claims a replaced generation is dead is checked by the first
// access through a surviving header.
func TestRetiredGenerationAccessIsDetected(t *testing.T) {
	tr := NewTracker()
	s := make([]byte, 2, 2)
	tr.Allocate("s", "a.go:1", s)
	old := s
	s = append(s, 1)
	tr.ObserveAppend(old, s, ExpectReplaces, "a.go:2", true)
	tr.RetireIfReplaced(old, s, "a.go:2")
	tr.LoadValue(s, "a.go:3") // the current generation is fine
	if len(tr.Violations()) != 0 {
		t.Fatalf("retiring the old generation must not affect the new one: %v", violationCodes(tr))
	}
	tr.LoadValue(old, "a.go:4") // a surviving header
	if !containsStr(violationCodes(tr), "use_after_free") {
		t.Fatalf("access after retirement must be detected: %v", violationCodes(tr))
	}
	if !containsStr(eventKinds(tr), "generation_retire") {
		t.Fatalf("retirement must be reported as generation_retire: %v", eventKinds(tr))
	}
}

// Retiring on a wrong in-place assumption retires the generation that is
// still current.
func TestRetireIfReplacedIgnoresInPlaceAppend(t *testing.T) {
	tr := NewTracker()
	s := make([]byte, 1, 4)
	tr.Allocate("s", "a.go:1", s)
	old := s
	s = append(s, 1)
	tr.ObserveAppend(old, s, "", "a.go:2", true)
	tr.RetireIfReplaced(old, s, "a.go:2")
	tr.LoadValue(s, "a.go:3")
	if len(tr.Violations()) != 0 || containsStr(eventKinds(tr), "generation_retire") {
		t.Fatalf("an in-place append retires nothing: %v %v", eventKinds(tr), violationCodes(tr))
	}
	tr.RetireGeneration(old, "a.go:4") // unconditional (a seeded wrong plan)
	tr.LoadValue(s, "a.go:5")
	if !containsStr(violationCodes(tr), "use_after_free") {
		t.Fatalf("retiring the current generation must be detected: %v", violationCodes(tr))
	}
}

// A plan's class claim is contradicted by what happened.
func TestAppendClassMismatchIsDetected(t *testing.T) {
	grow := NewTracker()
	s := make([]byte, 2, 2)
	grow.Allocate("s", "a.go:1", s)
	old := s
	s = append(s, 1)
	grow.ObserveAppend(old, s, ExpectInPlace, "a.go:2", true)
	if !containsStr(violationCodes(grow), "append_class_mismatch") {
		t.Fatalf("planned in place but grew: %v", violationCodes(grow))
	}

	same := NewTracker()
	u := make([]byte, 1, 4)
	same.Allocate("u", "b.go:1", u)
	old = u
	u = append(u, 1)
	same.ObserveAppend(old, u, ExpectReplaces, "b.go:2", true)
	if !containsStr(violationCodes(same), "append_class_mismatch") {
		t.Fatalf("planned replacing but stayed in place: %v", violationCodes(same))
	}

	ok := NewTracker()
	w := make([]byte, 1, 4)
	ok.Allocate("w", "c.go:1", w)
	old = w
	w = append(w, 1)
	ok.ObserveAppend(old, w, ExpectInPlace, "c.go:2", true)
	if len(ok.Violations()) != 0 {
		t.Fatalf("a correct claim must be accepted: %v", violationCodes(ok))
	}
}

// Growth from nil starts a generation with no predecessor, and a slice that
// starts empty with capacity is tracked from the allocation.
func TestAppendFromNilAndEmptyCapacity(t *testing.T) {
	tr := NewTracker()
	var n []byte
	before := n
	n = append(n, 1)
	tr.ObserveAppend(before, n, ExpectReplaces, "a.go:1", true)
	if ev := tr.Events(); len(ev) != 2 || ev[1].Kind != "generation_replace" || !strings.Contains(ev[1].Detail, "first generation") {
		t.Fatalf("growth from nil: %+v", ev)
	}

	e := make([]byte, 0, 8)
	if a := tr.Allocate("e", "a.go:2", e); a == nil {
		t.Fatal("a zero-length slice with capacity owns storage and must be tracked")
	}
	old := e
	e = append(e, 1, 2)
	tr.ObserveAppend(old, e, ExpectInPlace, "a.go:3", true)
	tr.LoadValue(e, "a.go:4")
	if len(tr.Violations()) != 0 {
		t.Fatalf("appending within an allocation made empty with capacity: %v", violationCodes(tr))
	}
}
