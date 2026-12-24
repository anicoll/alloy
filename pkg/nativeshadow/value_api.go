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
	"slices"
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
func (tr *Tracker) LoadValue(value any, pos string) { tr.access(value, pos, "load", false) }

// access records a load or store. inPackage says that the storage was reached
// through a package variable, which therefore still holds it.
func (tr *Tracker) access(value any, pos, kind string, inPackage bool) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	if inPackage {
		tr.stillHeld(value, pos)
	}
	id := tr.registry.Lookup(value)
	if id == nil {
		tr.noteUnknown(value, pos)
		return
	}
	if a := tr.objs[id.ID]; a != nil && a.Placed {
		return // see ObservePlaced
	}
	tr.recordAccess(id.ID, pos, kind)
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
func (tr *Tracker) StoreValue(value any, pos string) { tr.access(value, pos, "store", false) }

// ReleaseValue marks the allocation for a value's storage as logically released.
// assumed says that the point follows from the end of a scope or a variable set
// to nil. Otherwise the analyser's plan proposed it.
func (tr *Tracker) ReleaseValue(value any, pos string, assumed ...bool) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.releaseValue(value, pos, assumed...)
}

func (tr *Tracker) releaseValue(value any, pos string, assumed ...bool) {
	id := tr.lookupHeld(value)
	if id == nil {
		tr.noteUnknown(value, pos)
		return
	}
	guess := len(assumed) > 0 && assumed[0]
	if a := tr.objs[id.ID]; a != nil && a.Placed {
		return // released by the place that owns it, not by a variable
	}
	if a := tr.objs[id.ID]; a != nil && a.State != StateReleased {
		a.assumed = guess
	}
	if guess {
		tr.release(id.ID, pos)
	} else {
		tr.planned(id.ID, pos)
	}
	// Update coverage tracking.
	if alloc, ok := tr.objs[id.ID]; ok {
		tr.relCount[alloc.SiteID]++
	}
}

// lookupHeld resolves the storage a header keeps alive. Unlike an access, a
// release also concerns a slice whose length is zero but whose capacity is not.
func (tr *Tracker) lookupHeld(value any) *identity {
	if id := tr.registry.Lookup(value); id != nil {
		return id
	}
	return tr.registry.lookupBase(dataPointer(value))
}

// noteUnknown records that the instrumentation met storage whose allocation
// it did not see: a parameter from untracked code, a conversion, a call
// result. Nothing is known about its lifetime, so this is a coverage gap and
// never a violation. A string, a scalar, and a struct or array of those are
// plain values, and nil or empty headers reach nothing: neither has a lifetime.
func (tr *Tracker) noteUnknown(value any, pos string) {
	if holdsReferences(reflect.ValueOf(value)) {
		tr.hb.noteGap("the variable used at " + pos + " holds references in its fields or elements: their storage is not tracked")
		return
	}
	if noStorage(value) || storageRangeOf(value).len == 0 {
		return
	}
	tr.hb.noteGap("storage used at " + pos + " was not seen allocated: its lifetime is not checked")
}

// ReleaseUnlessHeld is ReleaseValue for a variable that is set to nil but may
// only have borrowed its storage: while one of the variables it was copied
// from still holds the same storage, dropping the copy releases nothing.
func (tr *Tracker) ReleaseUnlessHeld(value any, pos string, holders ...any) {
	if !tr.held(value, holders) {
		tr.ReleaseValue(value, pos, true)
	}
}

// ReleaseGrown is ReleaseValue for a variable that borrowed its storage and is
// set to nil. It owns that storage only if one of its appends, at grown,
// allocated it.
func (tr *Tracker) ReleaseGrown(value any, pos string, grown ...string) {
	tr.mu.Lock()
	id := tr.lookupHeld(value)
	owned := false
	for _, at := range grown {
		owned = owned || id != nil && tr.objs[id.ID] != nil && tr.objs[id.ID].SiteID == "append@"+at
	}
	tr.mu.Unlock()
	if owned {
		tr.ReleaseValue(value, pos, true)
	}
}

// ReleaseUnlessOutlived is ReleaseValue at the end of a variable's scope. When
// a variable that outlives the scope holds the same storage, the end of the
// scope is not a release point and none is known: see Unplaced.
func (tr *Tracker) ReleaseUnlessOutlived(value any, pos string, holders ...any) {
	if tr.held(value, holders) {
		tr.Unplaced(value, pos)
		return
	}
	tr.ReleaseValue(value, pos, true)
}

// ReleaseIfLive releases storage whose planned release point this path does
// not reach.
func (tr *Tracker) ReleaseIfLive(value any, pos string) {
	tr.mu.Lock()
	id := tr.lookupHeld(value)
	live := id != nil && tr.objs[id.ID] != nil && tr.objs[id.ID].State == StateLive
	tr.mu.Unlock()
	if live {
		tr.ReleaseValue(value, pos, true)
	}
}

// Unplaced gives up the release obligation for storage that stays reachable
// after the variable that owned it. Accesses are still recorded, but no release
// point is checked against them, which is a coverage gap.
func (tr *Tracker) Unplaced(value any, pos string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	id := tr.lookupHeld(value)
	if id == nil {
		return
	}
	if a := tr.objs[id.ID]; a != nil && a.State == StateLive && !a.Placed {
		a.State, a.reported = StateSuperseded, true
		tr.hb.noteGap("storage allocated at " + a.AllocPos + " outlives its variable's scope at " + pos + ": no release point is checked for it")
	}
}

func (tr *Tracker) held(value any, holders []any) bool {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	id := tr.lookupHeld(value)
	if id == nil {
		return false
	}
	for _, h := range holders {
		if other := tr.lookupHeld(h); other != nil && other.ID == id.ID {
			return true
		}
	}
	return false
}

// ReleaseKnown releases like ReleaseValue but ignores storage the registry
// never allocated, as ObserveValue does for accesses.
func (tr *Tracker) ReleaseKnown(value any, pos string, assumed ...bool) {
	tr.mu.Lock()
	known := tr.lookupHeld(value) != nil
	tr.mu.Unlock()
	if known {
		tr.ReleaseValue(value, pos, assumed...)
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

// Assigned records that variable was assigned the allocation value refers to.
func (tr *Tracker) Assigned(value any, variable string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if id := tr.lookupHeld(value); id != nil {
		if a := tr.objs[id.ID]; a != nil && !slices.Contains(a.assigned, variable) {
			a.assigned = append(a.assigned, variable)
		}
	}
}

// WasAssigned reports whether value is storage that variable was assigned as a
// new allocation, or that one of its appends, at grown, allocated. Storage
// whose release obligation was given up does not count.
func (tr *Tracker) WasAssigned(value any, variable string, grown ...string) bool {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	id := tr.lookupHeld(value)
	if id == nil {
		return false
	}
	a := tr.objs[id.ID]
	if a == nil || a.waived {
		return false
	}
	return slices.Contains(a.assigned, variable) || slices.ContainsFunc(grown, func(at string) bool { return a.SiteID == "append@"+at })
}

// Moved records that `variable = from` copied the reference to value: variable
// may release that storage if from owned it. Without from, it was copied from
// a package variable, a field or an element. from is an append site if variable
// grew the storage.
func (tr *Tracker) Moved(value any, variable string, from ...string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	id := tr.lookupHeld(value)
	if id == nil {
		return
	}
	a := tr.objs[id.ID]
	if a == nil || slices.Contains(a.owners(), variable) {
		return
	}
	if len(from) == 0 || a.SiteID == from[0] || slices.Contains(a.owners(), from[0]) {
		a.moved = append(a.moved, variable)
	}
}

// owners lists the variables that owned the allocation, in order.
func (a *Allocation) owners() []string { return slices.Concat(a.assigned, a.moved) }

// IfAssigned returns the value to release for variable, or nil if the variable
// only borrows that storage, as after a call that returned one of its
// arguments. others are pairs of a variable and its value. The storage is
// borrowed while one of them that owned it earlier still holds it. If variable
// never owned it, ownership passed to it only if the last owner is one of
// others and holds something else by now. If the last owner is not one of them,
// the release is not known, unless another variable still holds the storage.
func (tr *Tracker) IfAssigned(value any, variable string, others ...any) any {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	id := tr.lookupHeld(value)
	if id == nil || tr.objs[id.ID] == nil {
		return value
	}
	a := tr.objs[id.ID]
	owners := a.owners()
	at := slices.Index(owners, variable)
	passed := at >= 0
	if !passed {
		at = len(owners)
	}
	held := false
	for i := 0; i+1 < len(others); i += 2 {
		n := slices.Index(owners, others[i].(string))
		other := tr.lookupHeld(others[i+1])
		same := other != nil && other.ID == id.ID
		held = held || same
		if n < 0 || n >= at {
			continue
		}
		if same {
			a.borrowed = true
			return nil
		}
		passed = passed || n == len(owners)-1
	}
	if slices.Contains(a.assigned, variable) || passed && a.State != StateReleased {
		return value
	}
	a.borrowed, a.unowned = true, a.unowned || !held
	return nil
}

// Replaced gives up the release obligation for the storage a variable held
// before it was assigned the result of a call that received it, unless the call
// returned the same storage. The callee may have kept, copied or dropped it.
func (tr *Tracker) Replaced(before, after any, pos string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	old, now := tr.lookupHeld(before), tr.lookupHeld(after)
	if old == nil || now != nil && now.ID == old.ID {
		return
	}
	if a := tr.objs[old.ID]; a != nil && a.State == StateLive {
		a.State, a.reported = StateSuperseded, true
		tr.hb.noteGap("storage allocated at " + a.AllocPos + " was replaced at " + pos + " by the result of a call that received it: no release point is checked for it")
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
	tr.finishFault()
	ids := make([]int, 0, len(tr.objs))
	for id := range tr.objs {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		a := tr.objs[id]
		if a != nil && !a.Placed && !a.waived && (a.State == StateLive && a.borrowed || a.unowned && !a.reported) {
			tr.hb.noteGap("storage allocated at " + a.AllocPos + " was last held by a variable that got it from a call: no release point is checked for it")
		} else if a != nil && a.State == StateLive && !a.Placed && !a.waived {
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

// holdsReferences reports whether v is a struct or array with a part that
// refers to other storage.
func holdsReferences(v reflect.Value) bool {
	refers := func(part reflect.Value) bool {
		switch part.Kind() {
		case reflect.Slice, reflect.Map, reflect.Pointer, reflect.Interface, reflect.UnsafePointer:
			return !part.IsNil()
		}
		return holdsReferences(part)
	}
	switch v.Kind() {
	case reflect.Array:
		switch v.Type().Elem().Kind() {
		case reflect.Slice, reflect.Map, reflect.Pointer, reflect.Interface, reflect.UnsafePointer, reflect.Struct, reflect.Array:
		default:
			return false // plain elements, perhaps many
		}
		for i := range v.Len() {
			if refers(v.Index(i)) {
				return true
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if refers(v.Field(i)) {
				return true
			}
		}
	}
	return false
}

// noStorage reports whether nothing with a lifetime can be accessed through
// value: a nil or zero-capacity slice, a nil map, pointer, channel or function,
// or a struct, array, string or scalar, which is copied rather than referenced.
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
	return true
}
