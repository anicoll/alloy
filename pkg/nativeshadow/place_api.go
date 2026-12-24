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
	case a.State == StateLive && a.regrown:
		a.State = StateSuperseded
		tr.hb.noteGap("the storage dropped at " + pos + " was in a slice that an append moved to a new array, and the old one may hold it: no release is checked there")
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

// ObservePath observes what a path refers to. Where evaluating it panics, there
// is no access to record.
func (tr *Tracker) ObservePath(path func() any, pos string) {
	if value, ok := evaluate(path); ok {
		tr.ObservePlaced(value, pos)
	}
}

// ObservePathArgument is ObserveArgument for a path.
func (tr *Tracker) ObservePathArgument(path func() any, pos string) {
	if value, ok := evaluate(path); ok {
		tr.ObserveArgument(value, pos)
	}
}

// Before records the accesses of an operand that is about to be evaluated. It
// returns nil: the transformer needs a comparison.
func Before(record func()) error {
	record()
	return nil
}

// Len is the built-in len, which the program may have redefined.
func Len[T any](v T) int { return reflect.ValueOf(v).Len() }

// Growing is called with the slice an append extends by added elements, or by an
// unknown number if added is negative. If they do not fit, the elements move to
// a new array while an older slice may still hold them, so setting an element
// of one of the two to nil does not end their use.
func Growing[T any](tr *Tracker, added int, v T) T {
	s := reflect.ValueOf(v)
	if s.Kind() != reflect.Slice || s.Len() == 0 || added >= 0 && s.Len()+added <= s.Cap() || !mayRefer(s.Type().Elem()) {
		return v
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	for i := range s.Len() {
		tr.eachReference(s.Index(i), func(a *Allocation) { a.regrown = true })
	}
	return v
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
	eachHeader(reflect.ValueOf(value), func(ref reflect.Value) {
		if a := tr.placedBy(ref); a != nil {
			a.State = StateSuperseded
		}
		// The receiver may copy the elements. They are not read here: the
		// program may be changing them under a lock it does not hold now.
		if key := containerKey(ref); key != 0 {
			if tr.handedOn == nil {
				tr.handedOn, tr.handedOnElem = map[uintptr]bool{}, map[reflect.Type]bool{}
			}
			tr.handedOn[key], tr.handedOnElem[ref.Type().Elem()] = true, true
		}
	})
}

// containerKey identifies the storage of a slice or map. All reslices that keep
// the capacity share the end of the backing array.
func containerKey(v reflect.Value) uintptr {
	switch v.Kind() {
	case reflect.Map:
		return v.Pointer()
	case reflect.Slice:
		if v.Cap() > 0 {
			return v.Pointer() + uintptr(v.Cap())*v.Type().Elem().Size()
		}
	}
	return 0
}

// ReleaseElement is ReleasePlaced for an element of container, or for a field
// of an element that is a struct.
func (tr *Tracker) ReleaseElement(container, value any, pos string) {
	tr.mu.Lock()
	if tr.mayBeShared(container) {
		if a := tr.placedBy(reflect.ValueOf(value)); a != nil && a.State == StateLive {
			a.State = StateSuperseded
			tr.hb.noteGap("the container of the element set to nil at " + pos + " was handed on, and its elements may have been copied: no release is checked there")
		}
	}
	tr.mu.Unlock()
	tr.ReleasePlaced(value, pos)
}

// mayBeShared reports whether code that is not instrumented may have copied the
// elements of container, or created it with elements of another one, as
// slices.Clone does. Caller holds tr.mu.
func (tr *Tracker) mayBeShared(container any) bool {
	v := reflect.ValueOf(container)
	key := containerKey(v)
	if key == 0 {
		return false
	}
	return tr.handedOn[key] || tr.handedOnElem[v.Type().Elem()] && tr.registry.lookupBase(v.Pointer()) == nil
}

// Copied handles the source of a copy or of an append of a whole slice: each
// reference in it is in two places from now on.
func Copied[T any](tr *Tracker, pos string, v T) T {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	s := reflect.ValueOf(v)
	if s.Kind() != reflect.Slice || !mayRefer(s.Type().Elem()) {
		return v
	}
	for i := range s.Len() {
		tr.eachReference(s.Index(i), func(a *Allocation) {
			if a.State == StateLive {
				a.State = StateSuperseded
				tr.hb.noteGap("elements copied at " + pos + " refer to storage allocated at " + a.AllocPos + ": no release point is checked for it")
			}
		})
	}
	return v
}

// placedBy returns the placed storage that a slice, map or pointer refers to.
func (tr *Tracker) placedBy(ref reflect.Value) *Allocation {
	switch ref.Kind() {
	case reflect.Slice, reflect.Map, reflect.Pointer:
		if id := tr.registry.lookupBase(ref.Pointer()); id != nil {
			if a := tr.objs[id.ID]; a != nil && a.Placed {
				return a
			}
		}
	}
	return nil
}

// eachReference visits the placed storage v refers to, itself or through its
// fields and array elements. Caller holds tr.mu.
func (tr *Tracker) eachReference(v reflect.Value, visit func(*Allocation)) {
	eachHeader(v, func(ref reflect.Value) {
		if a := tr.placedBy(ref); a != nil {
			visit(a)
		}
	})
}

// eachHeader visits every slice, map and pointer in v that is not nil.
func eachHeader(v reflect.Value, visit func(reflect.Value)) {
	switch v.Kind() {
	case reflect.Interface:
		eachHeader(v.Elem(), visit)
	case reflect.Slice, reflect.Map, reflect.Pointer:
		if !v.IsNil() {
			visit(v)
		}
	case reflect.Array:
		if mayRefer(v.Type().Elem()) {
			for i := range v.Len() {
				eachHeader(v.Index(i), visit)
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			eachHeader(v.Field(i), visit)
		}
	}
}

// mayRefer reports whether a value of type t can refer to placed storage.
func mayRefer(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Slice, reflect.Map, reflect.Pointer, reflect.Interface:
		return true
	case reflect.Struct:
		for i := range t.NumField() {
			if mayRefer(t.Field(i).Type) {
				return true
			}
		}
	case reflect.Array:
		return mayRefer(t.Elem())
	}
	return false
}
