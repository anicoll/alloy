// Value-based API for the nativeshadow tracker.
//
// These methods resolve allocation identities from the underlying storage
// of a value, rather than requiring the caller to thread an explicit ID.
// This is the only sound mechanism in plain Go that doesn't require
// changing function signatures (which would be observable via reflection).
package nativeshadow

import (
	"fmt"
	"reflect"
	"sort"
)

// Allocate registers a value's storage and returns its allocation.
// If the storage is already tracked (alias), the existing allocation is returned.
func (tr *Tracker) Allocate(site, pos string, value any) *Allocation {
	tr.mu.Lock()
	defer tr.mu.Unlock()

	id := tr.registry.Allocate(site, pos, value)
	if id == nil || id.ID == 0 {
		// Zero-length or scalar: no storage identity to track.
		return nil
	}

	// Storage already tracked (alias or re-registration): keep the existing
	// allocation and its state. Re-registering must not resurrect a
	// released identity.
	if existing, ok := tr.objs[id.ID]; ok && existing != nil {
		return existing
	}

	// Update site generation tracking.
	tr.siteGen[id.Site] = id.Gen

	// Update coverage tracking.
	tr.allocCount[site]++

	// Store the allocation in the tracker's state.
	tr.objs[id.ID] = &Allocation{
		ID:         id.ID,
		Generation: id.Gen,
		SiteID:     site,
		State:      StateLive,
		AllocPos:   pos,
	}

	// Record the allocation event.
	seq := len(tr.events) + 1
	tr.events = append(tr.events, Event{
		Seq: seq, Goroutine: 0, Kind: "alloc", ObjectID: id.ID, Generation: id.Gen,
		State: StateLive.String(), Pos: pos, Detail: site,
	})
	tr.attachRegion(tr.objs[id.ID], site, pos)

	return tr.objs[id.ID]
}

// LoadValue records a load through a value's storage.
func (tr *Tracker) LoadValue(value any, pos string) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	if noStorage(value) {
		return // a nil or empty value has no storage to access
	}
	id := tr.registry.Lookup(value)
	if id == nil {
		tr.recordViolation("unknown_access", fmt.Sprintf("access to untracked object"), "?", pos, "")
		return
	}
	tr.recordAccess(id.ID, pos, "load")
	// Update coverage tracking.
	if alloc, ok := tr.objs[id.ID]; ok {
		tr.accCount[alloc.SiteID]++
	}
}

// ObserveValue records a load like LoadValue but silently ignores storage the
// registry never allocated (for example a parameter that arrived from
// untracked code): it is used for accesses the instrumentation adds on a best
// effort basis, where an untracked value is not evidence of a violation.
func (tr *Tracker) ObserveValue(value any, pos string) {
	if noStorage(value) {
		return
	}
	tr.mu.Lock()
	known := tr.registry.Lookup(value) != nil
	tr.mu.Unlock()
	if known {
		tr.LoadValue(value, pos)
	}
}

// StoreValue records a store through a value's storage.
func (tr *Tracker) StoreValue(value any, pos string) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	if noStorage(value) {
		return
	}
	id := tr.registry.Lookup(value)
	if id == nil {
		tr.recordViolation("unknown_access", fmt.Sprintf("access to untracked object"), "?", pos, "")
		return
	}
	tr.recordAccess(id.ID, pos, "store")
	// Update coverage tracking.
	if alloc, ok := tr.objs[id.ID]; ok {
		tr.accCount[alloc.SiteID]++
	}
}

// ReleaseValue marks the allocation for a value's storage as logically released.
func (tr *Tracker) ReleaseValue(value any, pos string) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	id := tr.registry.Lookup(value)
	if id == nil {
		// A nil value owns no storage: the variable was already released
		// (set to nil) or never held an allocation.
		if v := reflect.ValueOf(value); !v.IsValid() || ((v.Kind() == reflect.Slice || v.Kind() == reflect.Ptr || v.Kind() == reflect.Map) && v.IsNil()) {
			return
		}
		tr.recordViolation("unknown_release", "release of untracked object", "?", pos, "")
		return
	}
	tr.release(id.ID, pos)
	// Update coverage tracking.
	if alloc, ok := tr.objs[id.ID]; ok {
		tr.relCount[alloc.SiteID]++
	}
}

// ReleaseKnown releases like ReleaseValue but ignores storage the registry
// never allocated, as ObserveValue does for accesses.
func (tr *Tracker) ReleaseKnown(value any, pos string) {
	tr.mu.Lock()
	known := tr.registry.Lookup(value) != nil
	tr.mu.Unlock()
	if known {
		tr.ReleaseValue(value, pos)
	}
}

// Waive gives up the release obligation of a value whose release the
// instrumentation could not place safely: the allocation stays observed, and
// Finish does not report it. The caller reports the coverage gap.
func (tr *Tracker) Waive(value any) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if id := tr.registry.Lookup(value); id != nil {
		if a := tr.objs[id.ID]; a != nil {
			a.waived = true
		}
	}
}

// release is the internal release implementation.
func (tr *Tracker) release(id int, pos string) { tr.releaseAs(id, pos, "release") }

// releaseAs releases like release, recording the event under the given kind
// (a retired storage generation is reported as generation_retire).
func (tr *Tracker) releaseAs(id int, pos, kind string) {
	tr.steps++
	a, ok := tr.objs[id]
	if !ok || a == nil {
		tr.recordViolation("unknown_release", fmt.Sprintf("release of untracked object #%d", id), fmt.Sprintf("#%d", id), pos, "")
		return
	}
	eventKind := kind
	g := tr.checkReleaseOrdering(id, pos)
	if a.State == StateReleased {
		eventKind = "duplicate_release"
		tr.recordViolation("double_release", fmt.Sprintf("duplicate release of object #%d (allocated at %s; first released at %s; released again at %s)", id, a.AllocPos, a.ReleasePos, pos)+tr.ruleSuffix(a), a.NameRef(), pos,
			"object is released again at another point in the schedule")
	}
	if a.State != StateReleased {
		a.State = StateReleased
		a.ReleasePos = pos
		tr.siteRel[a.SiteID]++
		tr.relCount[a.SiteID]++
		tr.noteMemberRelease(a, pos)
	}
	seq := len(tr.events) + 1
	tr.events = append(tr.events, Event{
		Seq: seq, Goroutine: g, Kind: eventKind, ObjectID: id, Generation: a.Generation,
		State: a.State.String(), Pos: pos, Detail: a.SiteID,
	})
}

// SubSlice records the creation of a subslice and returns the new subslice.
// The identity follows the storage automatically (range-based lookup).
func (tr *Tracker) SubSlice(value any, lo, hi int, pos string) any {
	tr.mu.Lock()
	defer tr.mu.Unlock()

	// Record the subslice creation as an access.
	id := tr.registry.Lookup(value)
	if id != nil {
		tr.recordAccess(id.ID, pos, "subslice")
	}

	// Return the subslice (identity follows storage automatically).
	// The actual subslicing is done by the caller; we just record the access.
	return value
}

// Finish records outstanding release obligations: allocations still live
// when the program terminates normally were never logically released.
// It is idempotent and safe to call once at the end of main.
func (tr *Tracker) Finish() {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.finishRegions()
	ids := make([]int, 0, len(tr.objs))
	for id := range tr.objs {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		a := tr.objs[id]
		if a != nil && a.State == StateLive && !a.waived {
			tr.recordViolation("outstanding_release",
				fmt.Sprintf("allocation %s from %s was never released", a.NameRef(), a.AllocPos),
				a.NameRef(), a.AllocPos, "no release point was reached before normal termination")
		}
	}
}

// SetRule records the analyser candidate rule behind a value's planned
// release, for diagnostics.
func (tr *Tracker) SetRule(value any, rule string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if id := tr.registry.Lookup(value); id != nil {
		if a, ok := tr.objs[id.ID]; ok && a != nil {
			a.Rule = rule
		}
	}
}

func (tr *Tracker) ruleSuffix(a *Allocation) string {
	if a == nil || a.Rule == "" {
		return ""
	}
	return "; candidate rule: " + a.Rule
}

// noStorage reports whether value is a nil or zero-capacity slice, map,
// pointer, channel or function: nothing can be accessed through it.
func noStorage(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Slice:
		return v.Cap() == 0
	case reflect.Map, reflect.Pointer, reflect.Chan, reflect.Func, reflect.Interface:
		return v.IsNil()
	}
	return false
}
