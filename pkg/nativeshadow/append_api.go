// Backing-storage generation events (issue #75).
//
// A growing append either reuses the backing array or allocates a
// replacement. ObserveAppend records which happened from the storage
// addresses before and after, independently of any static prediction, and
// RetireIfReplaced / RetireGeneration apply a plan's claim that the replaced
// generation is dead so a later access through a surviving header is caught.
package nativeshadow

import (
	"fmt"
	"reflect"
)

// Append classes a plan may expect, matching the analysis vocabulary.
const (
	ExpectInPlace  = "append_in_place"
	ExpectReplaces = "append_replaces_storage"
)

func dataPointer(value any) uintptr {
	if value == nil {
		return 0
	}
	v := reflect.ValueOf(value)
	if v.Kind() != reflect.Slice || v.IsNil() || v.Cap() == 0 {
		return 0
	}
	return v.Pointer()
}

// ObserveAppend records the effect of `after = append(before, ...)`.
//
//   - Same backing array: append_in_place on the existing generation.
//   - A different one: append_grow, then generation_replace for the new
//     generation. The replaced generation is superseded: surviving headers
//     may keep using it, and no release is claimed.
//
// expect, when set, is the plan's claim about this site; a contradicting
// observation is an append_class_mismatch violation. owned is false when
// the grown variable only borrows its storage, so the new generation is not
// expected to be released by this function.
func (tr *Tracker) ObserveAppend(before, after any, expect, pos string, owned bool) {
	defer tr.perturb()
	bb, ab := dataPointer(before), dataPointer(after)
	if ab == 0 {
		return // nothing was stored: no storage to follow
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	var old *identity
	if bb != 0 {
		old = tr.registry.lookupBase(bb)
	}
	oldID := 0
	if old != nil {
		oldID = old.ID
	}
	g, _ := tr.hb.tick()
	if bb == ab {
		tr.appendEvent(g, "append_in_place", oldID, pos, "")
		if expect == ExpectReplaces {
			tr.recordViolation("append_class_mismatch",
				fmt.Sprintf("append at %s was planned as replacing storage but grew in place", pos), refOf(oldID), pos,
				"the plan assumed a new generation; the old header still shares the live one")
		}
		return
	}
	tr.appendEvent(g, "append_grow", oldID, pos, "")
	if expect == ExpectInPlace {
		tr.recordViolation("append_class_mismatch",
			fmt.Sprintf("append at %s was planned as in place but replaced storage", pos), refOf(oldID), pos,
			"the plan assumed the generation was kept; a header for the old storage now diverges")
	}
	if old != nil {
		if a := tr.objs[old.ID]; a != nil && a.State == StateLive {
			a.State = StateSuperseded
		}
	}
	id := tr.registry.Allocate("append@"+pos, pos, after)
	if id == nil || id.ID == 0 {
		return
	}
	if _, ok := tr.objs[id.ID]; !ok {
		st := StateLive
		if !owned {
			st = StateSuperseded
		}
		tr.objs[id.ID] = &Allocation{ID: id.ID, Generation: id.Gen, SiteID: "append@" + pos, State: st, AllocPos: pos}
		tr.allocCount["append@"+pos]++
		tr.siteGen[id.Site] = id.Gen
		if tr.genPrev == nil {
			tr.genPrev = map[int]int{}
		}
		tr.genPrev[id.ID] = oldID
	}
	detail := "first generation"
	if oldID != 0 {
		detail = fmt.Sprintf("replaces #%d", oldID)
	}
	tr.appendEvent(g, "generation_replace", id.ID, pos, detail)
}

// RetireIfReplaced retires the generation behind `before` when the append
// moved to different storage: the plan's claim that the replaced generation
// is dead. An in-place append retires nothing.
func (tr *Tracker) RetireIfReplaced(before, after any, pos string) {
	bb, ab := dataPointer(before), dataPointer(after)
	if bb == 0 || bb == ab {
		return
	}
	tr.RetireGeneration(before, pos)
}

// RetireGeneration logically retires the generation behind value
// unconditionally. A later access through any header for it is reported like
// an access after release; retiring storage that is still the current
// generation (a wrong in-place assumption) is caught the same way.
func (tr *Tracker) RetireGeneration(value any, pos string) {
	defer tr.perturb()
	bb := dataPointer(value)
	if bb == 0 {
		return
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	id := tr.registry.lookupBase(bb)
	if id == nil {
		tr.recordViolation("unknown_release", "retirement of an untracked generation", "?", pos, "")
		return
	}
	tr.releaseAs(id.ID, pos, "generation_retire")
	if alloc, ok := tr.objs[id.ID]; ok {
		tr.relCount[alloc.SiteID]++
	}
}

func refOf(id int) string {
	if id == 0 {
		return "?"
	}
	return fmt.Sprintf("#%d", id)
}

func (tr *Tracker) appendEvent(g int, kind string, id int, pos, detail string) {
	gen := 0
	state := StateLive.String()
	if a := tr.objs[id]; a != nil {
		gen, state = a.Generation, a.State.String()
	}
	tr.events = append(tr.events, Event{Seq: len(tr.events) + 1, Goroutine: g, Kind: kind, ObjectID: id, Generation: gen, State: state, Pos: pos, Detail: detail})
}
