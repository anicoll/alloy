package nativeshadow

import (
	"fmt"
	"sort"
)

// Region events (issue #46 §9): logical region identities with generations.
// A region groups allocations that a plan manages together. Nothing is
// freed: release and reset are logical, and the stock collector keeps
// reclaiming memory.

// DefaultRegionLimit bounds simultaneously live regions of one plan.
const DefaultRegionLimit = 1024

// Region is one dynamic region instance.
type Region struct {
	ID       int
	Plan     string
	Gen      int // generation: incremented by RegionReset
	Released bool
	Pos      string
	members  map[int]bool
	borrowed map[int]bool
	aliases  []regionAlias
}

type regionAlias struct {
	alloc   int
	pos     string
	kind    string
	dropped bool
}

type regionState struct {
	siteRegion map[string]string  // allocation site -> region plan
	auto       map[string]*Region // plan -> current automatic region
	ended      map[int]bool       // region id -> every member of the generation is released
	next       int
	byID       map[int]*Region
	live       map[string]int
	limit      int
	genOf      map[string]int
}

func (tr *Tracker) rs() *regionState {
	if tr.regions == nil {
		tr.regions = &regionState{next: 1, byID: map[int]*Region{}, live: map[string]int{}, genOf: map[string]int{}, limit: DefaultRegionLimit, siteRegion: map[string]string{}, auto: map[string]*Region{}, ended: map[int]bool{}}
	}
	return tr.regions
}

// SetRegionLimit sets the live-region bound per plan used to detect unbounded
// accumulation.
func (tr *Tracker) SetRegionLimit(n int) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.rs().limit = n
}

func (tr *Tracker) regionEvent(kind string, r *Region, alloc int, pos, detail string) {
	tr.events = append(tr.events, Event{Seq: len(tr.events) + 1, Kind: kind, ObjectID: r.ID, Generation: r.Gen, State: regionState0(r), Pos: pos, Detail: fmt.Sprintf("%s %s", r.Plan, detail)})
	_ = alloc
}

func regionState0(r *Region) string {
	if r.Released {
		return "released"
	}
	return "live"
}

// RegionCreate starts a new region for the plan.
func (tr *Tracker) RegionCreate(plan, pos string) *Region {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.regionCreateLocked(plan, pos)
}

func (tr *Tracker) regionCreateLocked(plan, pos string) *Region {
	tr.steps++
	st := tr.rs()
	r := &Region{ID: st.next, Plan: plan, Pos: pos, members: map[int]bool{}, borrowed: map[int]bool{}}
	st.next++
	st.byID[r.ID] = r
	st.live[plan]++
	tr.regionEvent("region_create", r, 0, pos, "")
	if st.live[plan] > st.limit {
		tr.recordViolation("region_accumulation", fmt.Sprintf("%d regions of plan %s are live at once (limit %d): completed regions are not being released", st.live[plan], plan, st.limit), fmt.Sprintf("region#%d", r.ID), pos, "release or reset each region before creating the next")
	}
	return r
}

// RegionAllocate registers value's storage as a member of r.
func (tr *Tracker) RegionAllocate(r *Region, site, pos string, value any) {
	a := tr.Allocate(site, pos, value)
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if a == nil {
		return
	}
	if r.Released {
		tr.recordViolation("region_incorrect_membership", fmt.Sprintf("allocation %s joins region#%d after it was released", a.NameRef(), r.ID), a.NameRef(), pos, "")
		return
	}
	if r.borrowed[a.ID] {
		tr.recordViolation("region_incorrect_membership", fmt.Sprintf("allocation %s is borrowed by region#%d and cannot also be a member", a.NameRef(), r.ID), a.NameRef(), pos, "")
		return
	}
	if a.RegionID != 0 && a.RegionID != r.ID {
		tr.recordViolation("region_incorrect_membership", fmt.Sprintf("allocation %s already belongs to region#%d, not region#%d", a.NameRef(), a.RegionID, r.ID), a.NameRef(), pos, "")
		return
	}
	a.RegionID, a.RegionGen = r.ID, r.Gen
	r.members[a.ID] = true
	tr.regionEvent("region_allocate", r, a.ID, pos, a.SiteID)
}

// RegionBorrow records that r references external storage it does not own.
func (tr *Tracker) RegionBorrow(r *Region, pos string, value any) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if noStorage(value) {
		return
	}
	if id := tr.registry.Lookup(value); id != nil {
		if a := tr.objs[id.ID]; a != nil && a.RegionID == r.ID {
			tr.recordViolation("region_incorrect_membership", fmt.Sprintf("storage %s is a member of region#%d, not borrowed", a.NameRef(), r.ID), a.NameRef(), pos, "")
			return
		}
		r.borrowed[id.ID] = true
	}
	tr.regionEvent("region_borrow", r, 0, pos, "")
}

// RegionEscape records that a reference to a member outlives the region's
// current generation (a surviving external alias). It is an obligation: the
// region must not be reset or reused while the alias is outstanding unless
// RegionDropAlias is called.
func (tr *Tracker) RegionEscape(r *Region, pos, kind string, value any) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if noStorage(value) {
		return
	}
	id := tr.registry.Lookup(value)
	if id == nil || !r.members[id.ID] {
		tr.recordViolation("region_incorrect_membership", fmt.Sprintf("escape of storage that is not a member of region#%d", r.ID), fmt.Sprintf("region#%d", r.ID), pos, "")
		return
	}
	r.aliases = append(r.aliases, regionAlias{alloc: id.ID, pos: pos, kind: kind})
	tr.regionEvent("region_escape", r, id.ID, pos, kind)
}

// RegionDropAlias marks the escape recorded for value as no longer usable.
func (tr *Tracker) RegionDropAlias(r *Region, value any) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if id := tr.registry.Lookup(value); id != nil {
		for i := range r.aliases {
			if r.aliases[i].alloc == id.ID {
				r.aliases[i].dropped = true
			}
		}
	}
}

// RegionAccess records an access to value that the plan says belongs to r.
func (tr *Tracker) RegionAccess(r *Region, value any, pos string) {
	if noStorage(value) {
		return
	}
	tr.mu.Lock()
	id := tr.registry.Lookup(value)
	if id != nil {
		if a := tr.objs[id.ID]; a != nil && a.RegionID != r.ID && !r.borrowed[id.ID] {
			tr.steps++
			tr.recordViolation("region_incorrect_membership", fmt.Sprintf("access at %s to %s which belongs to region#%d, not region#%d", pos, a.NameRef(), a.RegionID, r.ID), a.NameRef(), pos, "the plan's region membership is wrong")
			tr.mu.Unlock()
			return
		}
	}
	tr.mu.Unlock()
	tr.ObserveValue(value, pos)
}

func (tr *Tracker) endGeneration(r *Region, pos string) {
	for id := range r.members {
		a := tr.objs[id]
		if a != nil && a.State == StateLive {
			a.State = StateReleased
			a.ReleasePos = pos
			a.Rule = "region_reuse"
			tr.relCount[a.SiteID]++
			tr.siteRel[a.SiteID]++
		}
	}
}

// RegionRelease logically ends r.
func (tr *Tracker) RegionRelease(r *Region, pos string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	if r.Released {
		tr.recordViolation("region_duplicate_release", fmt.Sprintf("region#%d (plan %s) released twice (created at %s)", r.ID, r.Plan, r.Pos), fmt.Sprintf("region#%d", r.ID), pos, "")
		tr.regionEvent("region_duplicate_release", r, 0, pos, "")
		return
	}
	tr.outstandingAliases(r, pos, "released")
	r.Released = true
	tr.endGeneration(r, pos)
	tr.rs().live[r.Plan]--
	tr.regionEvent("region_release", r, 0, pos, "")
}

// RegionReset ends the current generation and reuses the region identity
// for the next one.
func (tr *Tracker) RegionReset(r *Region, pos string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	if r.Released {
		tr.recordViolation("region_duplicate_release", fmt.Sprintf("region#%d reset after release", r.ID), fmt.Sprintf("region#%d", r.ID), pos, "")
		return
	}
	tr.outstandingAliases(r, pos, "reused")
	tr.endGeneration(r, pos)
	r.Gen++
	r.members = map[int]bool{}
	r.borrowed = map[int]bool{}
	r.aliases = nil
	tr.regionEvent("region_reset", r, 0, pos, "")
}

func (tr *Tracker) outstandingAliases(r *Region, pos, what string) {
	for _, al := range r.aliases {
		if !al.dropped {
			tr.recordViolation("region_reuse_outstanding_reference", fmt.Sprintf("region#%d (plan %s) %s at %s while a %s reference to member #%d from %s is outstanding", r.ID, r.Plan, what, pos, al.kind, al.alloc, al.pos), fmt.Sprintf("region#%d", r.ID), pos, "an escaping child survives the region boundary")
		}
	}
}

// regionViolation reports an access to a member of an ended region
// generation and returns whether it handled the access.
func (tr *Tracker) regionViolation(a *Allocation, id int, pos string) bool {
	if a.RegionID == 0 || tr.regions == nil {
		return false
	}
	r := tr.regions.byID[a.RegionID]
	if r == nil {
		return false
	}
	msg := fmt.Sprintf("access at %s to %s (allocated at %s) after region#%d (plan %s) ended generation %d (released at %s); access through a surviving child reference", pos, a.NameRef(), a.AllocPos, r.ID, r.Plan, a.RegionGen, a.ReleasePos)
	if !r.Released {
		msg += fmt.Sprintf("; the region is now in generation %d and its storage backs different objects", r.Gen)
	}
	tr.recordViolation("region_access_after_release", msg, a.NameRef(), pos, "the region plan released or reused storage that is still referenced")
	return true
}

func (tr *Tracker) finishRegions() {
	if tr.regions == nil {
		return
	}
	ids := make([]int, 0, len(tr.regions.byID))
	for id := range tr.regions.byID {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if r := tr.regions.byID[id]; !r.Released && !tr.regions.ended[id] {
			tr.recordViolation("region_outstanding", fmt.Sprintf("region#%d (plan %s, created at %s) was never released", r.ID, r.Plan, r.Pos), fmt.Sprintf("region#%d", r.ID), r.Pos, "no release point was reached before normal termination")
		}
	}
}

// MapRegion declares that allocations at site belong to the region plan. The
// instrumented program calls it before the allocation: the tracker then
// manages one region per plan, derived from the plan's own events. The first
// allocation creates the region; each later allocation after every member of
// the current generation was released (the plan's iteration boundary) starts
// the next generation.
func (tr *Tracker) MapRegion(site, plan string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.rs().siteRegion[site] = plan
}

// attachRegion joins a freshly registered allocation to its plan's region.
func (tr *Tracker) attachRegion(a *Allocation, site, pos string) {
	if tr.regions == nil {
		return
	}
	plan, ok := tr.regions.siteRegion[site]
	if !ok {
		return
	}
	st := tr.regions
	r := st.auto[plan]
	switch {
	case r == nil:
		r = tr.regionCreateLocked(plan, pos)
		st.auto[plan] = r
	case st.ended[r.ID]:
		delete(st.ended, r.ID)
		r.Gen++
		r.members = map[int]bool{}
		r.borrowed = map[int]bool{}
		r.aliases = nil
		tr.regionEvent("region_reset", r, 0, pos, "next generation")
	}
	a.RegionID, a.RegionGen = r.ID, r.Gen
	r.members[a.ID] = true
	tr.regionEvent("region_allocate", r, a.ID, pos, a.SiteID)
}

// noteMemberRelease ends the region generation once all its members are
// released.
func (tr *Tracker) noteMemberRelease(a *Allocation, pos string) {
	if tr.regions == nil || a.RegionID == 0 {
		return
	}
	r := tr.regions.byID[a.RegionID]
	if r == nil || r.Released || a.RegionGen != r.Gen || tr.regions.ended[r.ID] {
		return
	}
	for id := range r.members {
		if m := tr.objs[id]; m != nil && m.State == StateLive {
			return
		}
	}
	tr.regions.ended[r.ID] = true
	tr.regionEvent("region_release", r, 0, pos, "generation ended")
}
