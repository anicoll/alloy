// Storage allocated straight into a field, element or pointer target.
//
// Such storage is owned by the place that holds it, not by a variable. It is
// released when that place is set to nil; the end of a variable's scope, or a
// variable set to nil, releases nothing, and no release is expected of it. The
// claim is dropped when a reference is copied to another place or leaves the
// instrumented code, because the first place is then not the only owner.
package nativeshadow

import "reflect"

// Placed registers v, which was allocated for a place, and returns it.
func Placed[T any](tr *Tracker, site, pos string, v T) T {
	tr.place(site, pos, v)
	return v
}

func (tr *Tracker) place(site, pos string, value any) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	id := tr.registry.Allocate(site, pos, value)
	if id == nil || id.ID == 0 {
		return
	}
	if a := tr.objs[id.ID]; a != nil {
		// A function of the package allocated and returned it. Its variable
		// no longer owes a release.
		if !a.Placed && a.State == StateLive {
			a.State = StateSuperseded
		}
		return
	}
	tr.siteGen[id.Site] = id.Gen
	tr.allocCount[site]++
	tr.objs[id.ID] = &Allocation{ID: id.ID, Generation: id.Gen, SiteID: site, State: StateLive, AllocPos: pos, Placed: true}
	tr.events = append(tr.events, Event{
		Seq: len(tr.events) + 1, Kind: "alloc_placed", ObjectID: id.ID, Generation: id.Gen,
		State: StateLive.String(), Pos: pos, Detail: site,
	})
}

// ReleasePlaced is called before a place is set to nil, with what it holds.
func (tr *Tracker) ReleasePlaced(value any, pos string) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if noStorage(value) || backingRangeOf(value).len == 0 {
		return
	}
	id := tr.lookupHeld(value)
	if id == nil {
		tr.hb.noteGap("storage dropped from a field or element at " + pos + " was not seen allocated: its later use is not checked")
		return
	}
	a := tr.objs[id.ID]
	switch {
	case a == nil || !a.Placed:
		tr.hb.noteGap("storage dropped from a field or element at " + pos + " belongs to a variable or was handed on: its later use is not checked")
	case a.State == StateLive:
		tr.release(id.ID, pos)
	}
}

// ObservePlaced records an access through value when it refers to placed
// storage. The transformer calls it for every operand that a statement reads
// or writes through, whatever variable it starts from. Storage that belongs to
// variables is recorded by LoadValue and StoreValue instead: those also follow
// a mention of a variable, which is no access of the storage behind it.
func (tr *Tracker) ObservePlaced(value any, pos string) {
	if noStorage(value) {
		return
	}
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if a := tr.placedAt(value); a != nil {
		tr.steps++
		tr.recordAccess(a.ID, pos, "load")
	}
}

func (tr *Tracker) placedAt(value any) *Allocation {
	if id := tr.registry.Lookup(value); id != nil {
		if a := tr.objs[id.ID]; a != nil && a.Placed {
			return a
		}
	}
	return nil
}

// ObserveArgument is ObservePlaced for a value handed to a call. The callee can
// reach what a struct or an array refers to; whether it does is not known.
func (tr *Tracker) ObserveArgument(value any, pos string) {
	tr.ObservePlaced(value, pos)
	v := reflect.ValueOf(value)
	if v.Kind() != reflect.Struct && v.Kind() != reflect.Array {
		return
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.eachReference(v, func(a *Allocation) {
		if a.State == StateReleased {
			tr.hb.noteGap("the value passed at " + pos + " holds storage released at " + a.ReleasePos + ": its use by the callee is not checked")
		}
	})
}

// ObservePath observes a path that the program may not evaluate itself: where
// evaluating it panics, there is no access to record.
func (tr *Tracker) ObservePath(path func() any, argument bool, pos string) {
	value, ok := evaluate(path)
	switch {
	case !ok:
	case argument:
		tr.ObserveArgument(value, pos)
	default:
		tr.ObservePlaced(value, pos)
	}
}

func evaluate(path func() any) (value any, ok bool) {
	defer func() { _ = recover() }()
	return path(), true
}

// Moved gives up the claims on the storage v refers to, which is about to be
// stored, returned or handed to code that is not instrumented. The transformer
// uses it only where a coverage gap is reported.
func Moved[T any](tr *Tracker, pos string, v T) T {
	tr.Leave(v, pos)
	return v
}

// Leave is Moved for a named result. An already released reference is given up
// too: taking the value out of its place and returning it is a transfer.
func (tr *Tracker) Leave(value any, pos string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	give := func(a *Allocation) { a.State = StateSuperseded }
	v := reflect.ValueOf(value)
	tr.eachReference(v, give)
	tr.eachElement(v, give)
}

// Copied handles the source of a copy or of an append of a whole slice: each
// reference in it is in two places from now on.
func Copied[T any](tr *Tracker, pos string, v T) T {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.eachElement(reflect.ValueOf(v), func(a *Allocation) {
		if a.State == StateLive {
			a.State = StateSuperseded
			tr.hb.noteGap("elements copied at " + pos + " refer to storage allocated at " + a.AllocPos + ": no release point is checked for it")
		}
	})
	return v
}

// eachElement visits the placed storage that the elements of a slice or map
// refer to.
func (tr *Tracker) eachElement(v reflect.Value, visit func(*Allocation)) {
	switch v.Kind() {
	case reflect.Slice:
		if mayRefer(v.Type().Elem()) {
			for i := range v.Len() {
				tr.eachReference(v.Index(i), visit)
			}
		}
	case reflect.Map:
		if mayRefer(v.Type().Elem()) || mayRefer(v.Type().Key()) {
			for it := v.MapRange(); it.Next(); {
				tr.eachReference(it.Key(), visit)
				tr.eachReference(it.Value(), visit)
			}
		}
	}
}

// eachReference visits the placed storage v refers to, itself or through its
// fields and array elements. Caller holds tr.mu.
func (tr *Tracker) eachReference(v reflect.Value, visit func(*Allocation)) {
	switch v.Kind() {
	case reflect.Interface:
		tr.eachReference(v.Elem(), visit)
	case reflect.Slice, reflect.Map, reflect.Pointer:
		if v.IsNil() {
			return
		}
		if id := tr.registry.lookupBase(v.Pointer()); id != nil {
			if a := tr.objs[id.ID]; a != nil && a.Placed {
				visit(a)
			}
		}
	case reflect.Array:
		if mayRefer(v.Type().Elem()) {
			for i := range v.Len() {
				tr.eachReference(v.Index(i), visit)
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			tr.eachReference(v.Field(i), visit)
		}
	}
}

// mayRefer reports whether a value of type t can refer to placed storage.
func mayRefer(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Slice, reflect.Map, reflect.Pointer, reflect.Interface, reflect.Struct:
		return true
	case reflect.Array:
		return mayRefer(t.Elem())
	}
	return false
}
