// Persistent slot ownership events (issue #76).
//
// A container slot holds one value at a time. Replacing it creates a new
// entry generation; the previous value is no longer in the slot but may
// still be reachable through readers. The API records what happened from
// the actual storage addresses, and applies a plan's claim that the previous
// value is dead (a retirement) so that a later access through a surviving
// reader is reported like an access after release.
//
// Events: entry_create (first value in a slot), entry_replace, entry_evict
// (the slot is emptied), entry_read, entry_retire (the plan claimed the
// previous value dead) and entry_reuse (the new value occupies the previous
// value's storage).
package nativeshadow

import "fmt"

type slotKey struct {
	root  string
	index int
}

// slotState is the dynamic state of one slot.
type slotState struct {
	gen  int // entry generation: increments on every replacement
	base uintptr
}

func (tr *Tracker) slot(root string, index int) *slotState {
	if tr.slots == nil {
		tr.slots = map[slotKey]*slotState{}
	}
	k := slotKey{root, index}
	s := tr.slots[k]
	if s == nil {
		s = &slotState{}
		tr.slots[k] = s
	}
	return s
}

func (tr *Tracker) entryEvent(kind string, id int, pos, detail string) {
	gen, state := 0, StateLive.String()
	if a := tr.objs[id]; a != nil {
		gen, state = a.Generation, a.State.String()
	}
	tr.events = append(tr.events, Event{Seq: len(tr.events) + 1, Kind: kind, ObjectID: id, Generation: gen, State: state, Pos: pos, Detail: detail})
}

// SlotReplace records `root[index] = new` where old is the value the slot
// held. retire is the plan's claim that old is dead once replaced.
//
// The stored value becomes owned by the slot: it is no longer the storing
// function's release obligation, and it is not outstanding at exit. The
// replaced value is likewise left to the collector unless retired.
func (tr *Tracker) SlotReplace(root string, index int, old, new any, pos string, retire bool) {
	defer tr.perturb()
	ob, nb := dataPointer(old), dataPointer(new)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	s := tr.slot(root, index)
	s.gen++
	label := fmt.Sprintf("%s[%d] gen %d", root, index, s.gen)
	var oldID int
	if ob != 0 {
		if id := tr.registry.lookupBase(ob); id != nil {
			oldID = id.ID
		}
	}
	var newID int
	if nb != 0 {
		if id := tr.registry.lookupBase(nb); id != nil {
			newID = id.ID
		}
	}
	switch {
	case nb == 0:
		tr.entryEvent("entry_evict", oldID, pos, label)
	case ob == 0:
		tr.entryEvent("entry_create", newID, pos, label)
	default:
		tr.entryEvent("entry_replace", newID, pos, fmt.Sprintf("%s replaces #%d", label, oldID))
	}
	if nb != 0 && ob == nb {
		tr.entryEvent("entry_reuse", newID, pos, label+" reuses the previous storage")
	}
	// The slot now owns the new value; it is no longer the storing
	// function's release obligation.
	if a := tr.objs[newID]; a != nil && a.State == StateLive {
		a.State = StateSuperseded
	}
	if oldID != 0 && oldID != newID {
		if a := tr.objs[oldID]; a != nil && a.State == StateLive {
			a.State = StateSuperseded
		}
		if retire {
			tr.releaseAs(oldID, pos, "entry_retire")
			if a := tr.objs[oldID]; a != nil {
				tr.relCount[a.SiteID]++
			}
		}
	}
	s.base = nb
}

// SlotRead records a read of root[index] into a variable. The returned
// header is a surviving reader of the slot's value until it is dropped, so
// later accesses through it are checked like any tracked alias.
func (tr *Tracker) SlotRead(root string, index int, value any, pos string) {
	defer tr.perturb()
	b := dataPointer(value)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	id := 0
	if b != 0 {
		if x := tr.registry.lookupBase(b); x != nil {
			id = x.ID
		}
	}
	tr.entryEvent("entry_read", id, pos, fmt.Sprintf("%s[%d] gen %d", root, index, tr.slot(root, index).gen))
}

// SlotGeneration returns the current entry generation of a slot.
func (tr *Tracker) SlotGeneration(root string, index int) int {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.slot(root, index).gen
}
