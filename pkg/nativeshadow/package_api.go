package nativeshadow

// Package variables. Any function can read, copy or drop what they hold, so
// the end of a function says nothing about its lifetime, and a release assumed
// elsewhere is disproved when a package variable turns out to hold the storage.

// OwnPackage records that the package variable name was assigned storage it
// allocated. appendPos, if set, is the append that may have allocated it.
func (tr *Tracker) OwnPackage(value any, name, appendPos string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	id := tr.lookupHeld(value)
	if id == nil {
		return
	}
	if a := tr.objs[id.ID]; a != nil && a.owner == "" && (appendPos == "" || a.SiteID == "append@"+appendPos) {
		a.owner = name
	}
}

// LoadValueInPackage is LoadValue for a package variable.
func (tr *Tracker) LoadValueInPackage(value any, pos string) {
	tr.access(value, pos, "load", true)
}

// StoreValueInPackage is StoreValue for a package variable.
func (tr *Tracker) StoreValueInPackage(value any, pos string) {
	tr.access(value, pos, "store", true)
}

// ObserveValueInPackage is ObserveValue for a package variable.
func (tr *Tracker) ObserveValueInPackage(value any, pos string) {
	if noStorage(value) {
		return
	}
	tr.mu.Lock()
	known := tr.registry.Lookup(value) != nil
	tr.mu.Unlock()
	if known {
		tr.access(value, pos, "load", true)
	}
}

// stillHeld withdraws an assumed release of storage that a package variable
// holds at pos (caller holds the mutex). A release that a plan proposed stays: the plan is wrong.
func (tr *Tracker) stillHeld(value any, pos string) {
	id := tr.lookupHeld(value)
	if id == nil {
		return
	}
	if a := tr.objs[id.ID]; a != nil && a.State == StateReleased && a.assumed {
		a.State = StateSuperseded
		tr.hb.noteGap("storage allocated at " + a.AllocPos + " is held by a package variable at " + pos + ": its release at " + a.ReleasePos + " is not checked")
	}
}

// DropPackage handles a package variable that is set to nil. That releases the
// storage the variable was itself assigned, unless its reference was stored in
// a place that is not followed. Otherwise the last holder is unknown.
func (tr *Tracker) DropPackage(value any, pos, name string, stored bool) {
	defer tr.perturb()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.stillHeld(value, pos)
	id := tr.lookupHeld(value)
	if id == nil {
		tr.noteUnknown(value, pos)
		return
	}
	a := tr.objs[id.ID]
	switch {
	case a == nil || a.State == StateReleased:
		// A plan released it: the last reference may go.
	case stored || a.owner != name:
		if a.State == StateLive {
			a.State = StateSuperseded
		}
		tr.hb.noteGap("storage allocated at " + a.AllocPos + " may have other holders when a package variable drops it at " + pos + ": no release is checked there")
	default:
		tr.releaseValue(value, pos, true)
	}
}
