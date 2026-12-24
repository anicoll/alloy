// Package nativeshadow provides the runtime support for native execution
// shadow instrumentation: it tracks allocation identities, generations,
// logical release points and accesses observed while the instrumented
// program runs under the stock Go runtime. Physical deallocation never
// happens; the stock GC remains responsible for memory reclamation.
package nativeshadow

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
)

// State is an allocation's lifecycle state.
type State int

const (
	StateLive     State = iota // allocated, not yet logically released
	StateReleased              // logically released at a release point
	// StateSuperseded: the storage was replaced by a growing append, or
	// outlived the variable that owned it, and no release was claimed for it. It stays accessible through surviving
	// headers and is left to the collector; it is not an outstanding release.
	StateSuperseded
)

// String renders the state for diagnostics.
func (s State) String() string {
	switch s {
	case StateReleased:
		return "released"
	case StateSuperseded:
		return "superseded"
	}
	return "live"
}

// Allocation is one dynamic allocation instance tracked by the shadow
// runtime: an identity (ID), the generation of the site that created it,
// its lifecycle state, and the positions that explain it.
type Allocation struct {
	waived     bool   // see Tracker.Waive
	regrown    bool   // see Growing
	ID         int    // allocation identity, unique per dynamic instance
	Generation int    // creating site generation; reused addresses must not validate stale IDs
	SiteID     string // static allocation site identity
	State      State
	AllocPos   string // source position of the allocation
	ReleasePos string // source position of the logical release (empty until released)
	Rule       string // analyser candidate rule that proposed the release, if any
	// RegionID is the dynamic region owning the allocation (0: none) and
	// RegionGen the region generation it was allocated in.
	RegionID  int
	RegionGen int
	// Placed marks storage owned by a field or element (see place_api.go).
	Placed bool
	// owner is the package variable the allocation was assigned to, and
	// assumed marks a release that rests on the end of a scope or on a
	// variable set to nil, not on a plan.
	owner   string
	assumed bool
	// assigned holds the variables the allocation was assigned to when it
	// was registered: see Tracker.Assigned.
	assigned []string
	// moved holds the variables that got ownership by a copy. borrowed and
	// unowned say that a variable was dropped without a release: any, or one
	// that never owned the storage. See IfAssigned. reported says that a gap
	// already names the missing release point.
	moved                       []string
	borrowed, unowned, reported bool
}

// NameRef renders the allocation identity for diagnostics ("#17").
func (a *Allocation) NameRef() string {
	if a == nil {
		return "<nil>"
	}
	return fmt.Sprintf("#%d", a.ID)
}

// Event is one dynamically observed allocation, access or logical release.
type Event struct {
	Seq        int    `json:"seq"`
	Goroutine  int    `json:"goroutine"`
	Kind       string `json:"kind"` // alloc, access, access_after_release, release, duplicate_release
	ObjectID   int    `json:"object_id"`
	Generation int    `json:"generation"`
	State      string `json:"state,omitempty"`
	Pos        string `json:"pos,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

// Violation is one lifetime violation observed by the shadow runtime,
// with the allocation/release/access positions that explain it.
type Violation struct {
	Code          string   `json:"code"`
	Message       string   `json:"message"`
	Object        string   `json:"object"`
	AllocationPos string   `json:"allocation_pos,omitempty"`
	ReleasePos    string   `json:"release_pos,omitempty"`
	AccessPos     string   `json:"access_pos,omitempty"`
	Hint          string   `json:"hint,omitempty"`
	Trace         []string `json:"trace,omitempty"`
}

// Report is the result of one native shadow run: the events observed,
// the violations found, and the coverage of the instrumentation.
type Report struct {
	Sound       bool        `json:"sound"`
	Complete    bool        `json:"complete"`
	Steps       int         `json:"steps"`
	Events      []Event     `json:"events,omitempty"`
	Violations  []Violation `json:"violations,omitempty"`
	Unsupported []string    `json:"unsupported,omitempty"`
	Gaps        []string    `json:"gaps,omitempty"`
	Coverage    Coverage    `json:"coverage"`
}

// Coverage records how much of the program the instrumentation reached.
type Coverage struct {
	AllocationSites int `json:"allocation_sites"`
	Accesses        int `json:"accesses"`
	Releases        int `json:"releases"`
	UnverifiedAlloc int `json:"unverified_allocations"`
}

// Tracker is the mutable state of one native shadow run. It is safe for
// concurrent use by multiple goroutines: the stock runtime may schedule
// accesses, releases and allocations in any order.
type Tracker struct {
	mu       sync.Mutex
	registry *Registry
	objs     map[int]*Allocation
	siteIDs  map[string]int
	siteGen  map[string]int
	nextID   int
	seq      int
	// genPrev maps a storage generation created by a growing append to the
	// generation it replaced (0: it grew from nil or untracked storage).
	genPrev map[int]int
	// slots is the dynamic state of every observed container slot.
	slots      map[slotKey]*slotState
	events     []Event
	violations []Violation
	seenKeys   map[string]bool
	released   map[int]string // object ID -> release position (for diagnostics)
	accesses   map[int][]string
	siteAcc    map[string]int
	siteRel    map[string]int
	allocCount map[string]int
	relCount   map[string]int
	accCount   map[string]int
	steps      int
	releasePos map[int]string
	accessPos  map[int][]string
	hb         *hbState
	regions    *regionState
	// planFault is the seeded fault of the plan, planFaults how many releases
	// it changed: see SeedPlan.
	planFault  string
	planFaults int
	// handedOn holds the containers whose elements may have been copied by
	// code that is not instrumented (see place_api.go).
	handedOn map[uintptr]bool
	// handedOnElem holds the element types of those containers.
	handedOnElem map[reflect.Type]bool
}

// NewTracker creates a ready-to-use tracker.
func NewTracker() *Tracker {
	tr := &Tracker{
		registry:   NewRegistry(),
		objs:       map[int]*Allocation{},
		siteIDs:    map[string]int{},
		siteGen:    map[string]int{},
		seenKeys:   map[string]bool{},
		released:   map[int]string{},
		accesses:   map[int][]string{},
		siteAcc:    map[string]int{},
		siteRel:    map[string]int{},
		allocCount: map[string]int{},
		relCount:   map[string]int{},
		accCount:   map[string]int{},
		releasePos: map[int]string{},
		accessPos:  map[int][]string{},
		hb:         newHB(),
	}
	return tr
}

// siteKey renders a static site identity from a position string.
func siteKey(pos string) string {
	if pos == "" {
		return "?"
	}
	// Use the full position string as the site key; the caller is
	// responsible for rendering "file:line" from the AST.
	return pos
}

// Alloc records the allocation of a new object at the given site.
func (tr *Tracker) Alloc(siteID, pos string) *Allocation {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	siteID = strings.TrimSpace(siteID)
	if siteID == "" {
		siteID = "?"
	}
	gen := tr.siteGen[siteID]
	tr.siteGen[siteID] = gen + 1
	tr.allocCount[siteID]++
	id := tr.nextID
	tr.nextID++
	a := &Allocation{
		ID:         id,
		Generation: gen,
		SiteID:     siteID,
		State:      StateLive,
		AllocPos:   pos,
	}
	tr.objs[id] = a
	tr.siteIDs[siteID] = id
	seq := len(tr.events) + 1
	tr.events = append(tr.events, Event{
		Seq: seq, Goroutine: 0, Kind: "alloc", ObjectID: id, Generation: gen,
		State: StateLive.String(), Pos: pos, Detail: siteID,
	})
	return a
}

// Release marks the allocation at the given identity as logically released.
// It reports a duplicate_release violation if the object was already
// released.
func (tr *Tracker) Release(id int, pos string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	a, ok := tr.objs[id]
	if !ok || a == nil {
		tr.recordViolation("unknown_release", fmt.Sprintf("release of untracked object #%d", id), fmt.Sprintf("#%d", id), pos, "")
		return
	}
	eventKind := "release"
	g := tr.checkReleaseOrdering(id, pos)
	if a.State == StateReleased {
		eventKind = "duplicate_release"
		tr.recordViolation("double_release", fmt.Sprintf("duplicate release of object #%d", id), a.NameRef(), pos,
			"object is released again at another point in the schedule")
	}
	if a.State != StateReleased {
		a.State = StateReleased
		tr.released[id] = pos
		tr.relCount[a.SiteID]++
		tr.siteRel[a.SiteID]++
	}
	seq := len(tr.events) + 1
	tr.events = append(tr.events, Event{
		Seq: seq, Goroutine: g, Kind: eventKind, ObjectID: id, Generation: a.Generation,
		State: a.State.String(), Pos: pos, Detail: a.SiteID,
	})
}

// Access records a load through the given identity.
func (tr *Tracker) Load(id int, pos string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	tr.recordAccess(id, pos, "load")
}

// Store records a store through the given identity.
func (tr *Tracker) Store(id int, pos string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.steps++
	tr.recordAccess(id, pos, "store")
}

func (tr *Tracker) recordAccess(id int, pos, kind string) {
	a, ok := tr.objs[id]
	if !ok || a == nil {
		tr.recordViolation("unknown_access", fmt.Sprintf("access to untracked object #%d", id), fmt.Sprintf("#%d", id), pos, "")
		return
	}
	g := tr.noteAccess(id, pos)
	tr.accesses[id] = append(tr.accesses[id], pos)
	tr.accCount[a.SiteID]++
	eventKind := "access"
	if a.State == StateReleased {
		eventKind = "access_after_release"
		if tr.regionViolation(a, id, pos) {
			seq := len(tr.events) + 1
			tr.events = append(tr.events, Event{Seq: seq, Goroutine: g, Kind: eventKind, ObjectID: id, Generation: a.Generation, State: a.State.String(), Pos: pos, Detail: a.SiteID + " " + kind})
			return
		}
		hint := "object is released after the last access that would need it"
		reuse := ""
		if strings.Contains(a.Rule, "buffer_reuse") {
			// Under a reuse plan the released object's storage backs the next
			// generation of the same site: a late access would read or
			// overwrite a different logical object.
			latest := tr.siteGen[a.SiteID] - 1
			reuse = fmt.Sprintf("; access after logical reuse: generation %d of its site (latest allocated: %d), storage would back a later generation", a.Generation, latest)
			hint = "an alias survives the iteration boundary; the reuse plan is incorrect for this path"
		}
		tr.recordViolation("use_after_free", fmt.Sprintf("access to freed object %s (allocated at %s; released at %s; accessed at %s; generation %d)", a.NameRef(), a.AllocPos, a.ReleasePos, pos, a.Generation)+tr.ruleSuffix(a)+reuse, a.NameRef(), pos,
			hint)
	}
	seq := len(tr.events) + 1
	tr.events = append(tr.events, Event{
		Seq: seq, Goroutine: g, Kind: eventKind, ObjectID: id, Generation: a.Generation,
		State: a.State.String(), Pos: pos, Detail: a.SiteID + " " + kind,
	})
}

func (tr *Tracker) recordViolation(code, msg, obj, pos, hint string) {
	if tr.seenKeys[code+pos+obj] {
		return
	}
	tr.seenKeys[code+pos+obj] = true
	v := Violation{
		Code: code, Message: msg, Object: obj, Hint: hint,
		Trace: renderTrace(tr.events),
	}
	if pos != "" {
		v.AccessPos = pos
	}
	tr.violations = append(tr.violations, v)
}

// renderTrace renders the event log as a replayable trace.
func renderTrace(events []Event) []string {
	out := make([]string, 0, len(events))
	for _, ev := range events {
		out = append(out, fmt.Sprintf("G%d:%s:%s #%d gen=%d %s",
			ev.Goroutine, ev.Kind, ev.State, ev.ObjectID, ev.Generation, ev.Detail))
	}
	return out
}

// Report returns the shadow report covering the run's events and violations.
func (tr *Tracker) Report() *Report {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	rep := &Report{
		Events:     append([]Event{}, tr.events...),
		Violations: append([]Violation{}, tr.violations...),
		Steps:      tr.steps,
	}
	for _, site := range sortedKeys(tr.allocCount) {
		rep.Coverage.AllocationSites += tr.allocCount[site]
	}
	for _, site := range sortedKeys(tr.accCount) {
		rep.Coverage.Accesses += tr.accCount[site]
	}
	for _, site := range sortedKeys(tr.relCount) {
		rep.Coverage.Releases += tr.relCount[site]
	}
	rep.Complete = len(tr.violations) == 0
	if rep.Complete {
		rep.Sound = true
	}
	return rep
}

// Events returns the recorded event log without the mutex.
func (tr *Tracker) Events() []Event {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return append([]Event{}, tr.events...)
}

// Violations returns the recorded violations without the mutex.
func (tr *Tracker) Violations() []Violation {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return append([]Violation{}, tr.violations...)
}

// Snapshot returns a copy of the event log for external comparison.
func (tr *Tracker) Snapshot() []Event {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return append([]Event{}, tr.events...)
}

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
