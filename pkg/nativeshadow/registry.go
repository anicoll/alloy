// Registry tracks allocation identities by their underlying storage.
// Identity is a dynamic property of the storage, not the static variable
// name: two concurrent calls to the same function each have their own
// dynamic allocation instances with distinct storages.
//
// The registry uses range-based lookup so that subslice views of the same
// backing array unify: a := make([]byte, 4096); b := a[:128]; c := b[16:]
// all resolve to the same identity because their storage ranges are all
// contained in the allocation's range.
package nativeshadow

import (
	"reflect"
	"sort"
	"sync"
)

// storageRange is one tracked allocation's byte range.
type storageRange struct {
	base uintptr // data pointer of the allocation
	len  int     // length in bytes
}

// contains reports whether [base, base+len) is contained in r.
func (r storageRange) contains(base uintptr, length int) bool {
	if length < 0 {
		return false
	}
	if r.len == 0 {
		return false
	}
	end := r.base + uintptr(r.len)
	return uintptr(base) >= r.base && uintptr(base)+uintptr(length) <= end
}

// identity is one tracked allocation instance.
type identity struct {
	ID    int
	Gen   int
	Site  string
	State State
	pin   any // pins the storage so the GC can't reuse the address
}

// Registry maps storage ranges → identities.
type Registry struct {
	mu     sync.Mutex
	allocs []trackedStorage
	byBase map[uintptr]*trackedStorage // fast path: base → storage
	// pages and large index allocs by address, so that looking up storage
	// nobody registered does not visit every allocation. pages lists, in
	// allocation order, the ranges that touch each page; large lists the
	// ranges that would fill too many pages.
	pages  map[uintptr][]int
	large  []int
	nextID int
}

const (
	pageBits = 12
	maxPages = 64
)

func (r *Registry) add(s trackedStorage) {
	i := len(r.allocs)
	r.allocs = append(r.allocs, s)
	r.byBase[s.rng.base] = &r.allocs[i]
	first, last := s.rng.base>>pageBits, (s.rng.base+uintptr(s.rng.len)-1)>>pageBits
	if last-first >= maxPages {
		r.large = append(r.large, i)
		return
	}
	for p := first; p <= last; p++ {
		r.pages[p] = append(r.pages[p], i)
	}
}

// containing returns the latest allocation that contains the range, or nil.
func (r *Registry) containing(base uintptr, length int) *identity {
	found := -1
	for _, list := range [][]int{r.pages[base>>pageBits], r.large} {
		for j := len(list) - 1; j >= 0 && list[j] > found; j-- {
			if r.allocs[list[j]].rng.contains(base, length) {
				found = list[j]
			}
		}
	}
	if found < 0 {
		return nil
	}
	return r.allocs[found].id
}

// trackedStorage is a range attached to an identity.
type trackedStorage struct {
	rng storageRange
	id  *identity
}

// NewRegistry creates a ready-to-use registry.
func NewRegistry() *Registry {
	return &Registry{
		byBase: map[uintptr]*trackedStorage{},
		pages:  map[uintptr][]int{},
	}
}

// Allocate registers a value's storage and returns its identity. If the
// storage is already tracked (alias), the existing identity is returned.
func (r *Registry) Allocate(site, pos string, value any) *identity {
	r.mu.Lock()
	defer r.mu.Unlock()

	rng := backingRangeOf(value)
	if rng.len == 0 {
		// Zero-capacity or scalar: no storage identity to track.
		return &identity{ID: 0, Gen: 0, Site: site, State: StateLive}
	}

	// Fast path: check if this exact base is already tracked.
	if s, ok := r.byBase[rng.base]; ok {
		return s.id
	}

	// Range-based lookup: find the allocation whose range contains this one.
	if id := r.containing(rng.base, rng.len); id != nil {
		return id
	}

	r.nextID++
	id := &identity{
		ID:    r.nextID,
		Gen:   r.nextID,
		Site:  site,
		State: StateLive,
		pin:   value, // pin the storage so the GC can't reuse the address
	}
	r.add(trackedStorage{rng: rng, id: id})
	return id
}

// Lookup resolves the identity for a value's storage via range-based lookup.
func (r *Registry) Lookup(value any) *identity {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lookupUnsafe(value)
}

// lookupUnsafe resolves without locking (caller must hold the mutex).
func (r *Registry) lookupUnsafe(value any) *identity {
	rng := storageRangeOf(value)
	if rng.len == 0 {
		return nil
	}
	// Fast path: check if this exact base is already tracked.
	if s, ok := r.byBase[rng.base]; ok {
		return s.id
	}
	return r.containing(rng.base, rng.len)
}

// backingRangeOf is the range an allocation registers: for a slice the whole
// backing array up to its capacity, so a later append within capacity (and a
// slice that starts empty) resolves to the same identity. Lookups still use
// storageRangeOf, the range a header can actually reach.
func backingRangeOf(value any) storageRange {
	if value != nil {
		if v := reflect.ValueOf(value); v.Kind() == reflect.Slice && !v.IsNil() {
			return storageRange{base: v.Pointer(), len: v.Cap() * int(v.Type().Elem().Size())}
		}
	}
	return storageRangeOf(value)
}

// lookupBase resolves the identity whose storage contains the address.
func (r *Registry) lookupBase(base uintptr) *identity {
	r.mu.Lock()
	defer r.mu.Unlock()
	if base == 0 {
		return nil
	}
	if s, ok := r.byBase[base]; ok {
		return s.id
	}
	return r.containing(base, 1)
}

// storageRangeOf extracts the storage byte range from a value.
func storageRangeOf(value any) storageRange {
	if value == nil {
		return storageRange{}
	}

	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Slice:
		if v.IsNil() {
			return storageRange{}
		}
		return storageRange{
			base: v.Pointer(),
			len:  v.Len() * int(v.Type().Elem().Size()),
		}
	case reflect.Array:
		// An array is copied into the interface: it has no address.
		return storageRange{}
	case reflect.Map:
		if v.IsNil() {
			return storageRange{}
		}
		// A map is its header: the address identifies it, whatever it holds.
		return storageRange{base: v.Pointer(), len: 1}
	case reflect.Ptr:
		if v.IsNil() {
			return storageRange{}
		}
		return storageRange{
			base: v.Pointer(),
			len:  int(v.Type().Elem().Size()),
		}
	case reflect.String:
		if v.Len() == 0 {
			return storageRange{}
		}
		// Strings are tracked by their data pointer and length.
		return storageRange{
			base: reflect.ValueOf(value).Pointer(),
			len:  v.Len(),
		}
	default:
		// Scalar, or a struct or array passed by value (a copy): no storage
		// identity.
		return storageRange{}
	}
}

// SortedIdentities returns all tracked identities in allocation order.
func (r *Registry) SortedIdentities() []*identity {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*identity, 0, len(r.allocs))
	for _, s := range r.allocs {
		out = append(out, s.id)
	}
	return out
}

// AllIds returns all tracked identity IDs in sorted order.
func (r *Registry) AllIds() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]int, 0, len(r.allocs))
	for _, s := range r.allocs {
		ids = append(ids, s.id.ID)
	}
	sort.Ints(ids)
	return ids
}

// ID returns the numeric ID of an identity, or 0 for nil.
func ID(id *identity) int {
	if id == nil {
		return 0
	}
	return id.ID
}
