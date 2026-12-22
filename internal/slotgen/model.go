// Package slotgen models ownership of values held in persistent container
// slots and what replacing or evicting a slot's value does to the previous
// value (issue #76).
//
// A store `c.slots[i] = v` ends the old value's place in the container. The
// previous allocation may be reused only if nothing else can still reach it:
// no reader returned it, retained it, published it, or still uses it after
// the store. This package establishes those facts per store, from every
// reader of the same container program-wide, and reports which strategies
// the facts would permit. It does not change a program.
//
// Slot identity is the container (struct field or global) plus an index.
// Fixed-size arrays have bounded slot identity; slices and maps are
// recorded but not eligible (issue #76 section 2: fixed slots first).
package slotgen

import (
	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/ownership"
)

// SchemaVersion is the report JSON schema version.
const SchemaVersion = 1

// Container kinds.
const (
	FixedArray = "fixed_array" // bounded slot identity
	SliceSlots = "slice"       // index identity, count unknown
	MapSlots   = "map"         // key identity, unbounded
	Unknown    = "unknown"
)

// Value ownership of the stored value.
const (
	OwnedFresh = "owned_fresh" // a fresh allocation, nothing else reaches it
	Borrowed   = "borrowed"    // parameter or captured value: owned elsewhere
	Aliased    = "aliased"     // fresh, but another reference survives the store
	UnknownVal = "unknown"
)

// Reader kinds (what a load from a slot does with the value).
const (
	ReadOnly      = "read_only_non_retaining"
	ReturnedAlias = "returned_alias"
	Retained      = "retained_reference"
	Published     = "published_reference"
	UnknownLife   = "unknown_lifetime"
)

// Fact codes for a store site.
const (
	SurvivingReader    = "surviving_reader"                    // a reader uses the old value after this store
	ReaderReturns      = "reader_returns_alias"                // some reader returns slot content
	ReaderRetains      = "reader_retains"                      // some reader keeps slot content
	ReaderUnknown      = "reader_unknown_lifetime"             // some reader's lifetime is not established
	ContainerEscapes   = "container_escapes"                   // the slots are reachable by code not analysed
	ContainerCopied    = "container_copied"                    // a copy of the container holds the same slot headers
	ReflectReach       = "container_reaches_reflect_or_unsafe" // the container is converted to an interface or unsafe.Pointer
	ForeignStorage     = "container_holds_foreign_storage"     // some store into the container is not a fresh allocation owned here
	CapObservable      = "capacity_observable"                 // capacity of a slot value or of the stored value is observed
	ConcurrentAccess   = "concurrent_access_possible"          // the store or a reader can run concurrently
	LockProtected      = "lock_protected"                      // a lock is held, which does not bound reader lifetime
	UnboundedSlots     = "unbounded_slot_identity"             // slice or map slots: not in the supported subset
	ValueBorrowed      = "stored_value_borrowed"               // the cache does not own the stored value
	ValueAliased       = "stored_value_aliased"                // the stored value has surviving references
	ValueNotFresh      = "stored_value_not_fresh"              // the store can run again without running the allocation again
	ValueUnknown       = "stored_value_unknown"                // origin of the stored value not established
	PointerElements    = "pointer_containing_elements"         // reuse needs pointer-free element storage
	FullyOverwritten   = "fully_overwritten_by_copy"           // the fresh value is completely written before the store
	EvictionOnly       = "eviction"                            // a store of nil: the slot is cleared, no value replaces it
	ReplacementUnknown = "replacement_order_unknown"           // a call that may run this store, through a function value, an interface or code that is not loaded, happens while an old value is still used
	TestsNotAnalysed   = "test_files_not_analysed"             // the package has test files that could not be loaded
	LineDirective      = "line_directive"                      // a //line directive in the store's file: positions do not identify code there
)

// Strategy names a transformation the facts would permit.
type Strategy string

// Strategies.
const (
	SlotReuse Strategy = "per_slot_reuse"
)

// Blocker is a reason a strategy is not permitted.
type Blocker struct {
	Strategy Strategy `json:"strategy"`
	Code     string   `json:"code"`
	Detail   string   `json:"detail,omitempty"`
}

// Reader is one load from a container's slots.
type Reader struct {
	Function   string `json:"function"`
	Position   string `json:"position"`
	Kind       string `json:"kind"`
	Detail     string `json:"detail,omitempty"`
	Locked     bool   `json:"lock_protected,omitempty"`
	Concurrent bool   `json:"concurrent,omitempty"`
}

// Root is a persistent ownership root: a container of slots.
type Root struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Slots   int64    `json:"slots,omitempty"`
	Element string   `json:"element_type"`
	Readers []Reader `json:"readers,omitempty"`
	Stores  int      `json:"stores"`
	Escapes bool     `json:"container_escapes,omitempty"`
	Copied  bool     `json:"container_copied,omitempty"`
	// Reflect is set when the container, or a value holding it, is
	// converted to an interface or unsafe.Pointer.
	Reflect bool `json:"container_reaches_reflect_or_unsafe,omitempty"`
	// Foreign is set when the whole container is assigned from another value.
	Foreign bool `json:"container_assigned_whole,omitempty"`
	// Evidence names the first instruction that made the container escape
	// or be copied, so a blocker can be traced to code.
	Evidence string `json:"escape_evidence,omitempty"`
}

// Site is the analysis of one store into a slot (or one map update).
type Site struct {
	ID       string `json:"id"`
	Root     string `json:"root"`
	Function string `json:"function"`
	Position string `json:"position"`
	// Op is "replace" for a store of a value, "evict" for a store of nil
	// and "delete" for a map delete.
	Op       string     `json:"op"`
	Value    string     `json:"stored_value"`
	Facts    []string   `json:"facts"`
	Eligible []Strategy `json:"eligible_strategies"`
	Blockers []Blocker  `json:"blockers,omitempty"`
	// Store is the instruction the site is about.
	Store ssa.Instruction `json:"-"`
	// Decision is the shared ownership decision for a replacing store. The
	// store is eligible only if it authorises.
	Decision *ownership.Decision `json:"-"`
	// order is what keeps the old value of the slot from being dead.
	order []ownership.Blocker
}

// Summary counts the report.
type Summary struct {
	Roots     int `json:"roots"`
	Stores    int `json:"stores"`
	Eligible  int `json:"eligible"`
	Borrowed  int `json:"borrowed"`
	Aliased   int `json:"aliased"`
	Surviving int `json:"surviving_reader"`
	Evictions int `json:"evictions"`
}

// Report is the result of analysing a program.
type Report struct {
	SchemaVersion int     `json:"schema_version"`
	Tool          string  `json:"tool_version"`
	Roots         []Root  `json:"roots"`
	Sites         []Site  `json:"sites"`
	Summary       Summary `json:"summary"`
	// Switch says whether the stores may be rewritten. The analysis does not
	// depend on it and leaves it nil, which means no.
	Switch *Switch `json:"rewrite,omitempty"`
}
