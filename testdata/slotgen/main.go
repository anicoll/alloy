// Command slotgen is the fixture for golife slots (issue #76): every
// container is a distinct type so each store is judged on its own readers.
package main

import (
	"fmt"
	"sync"
)

func consume(b []byte) int { return len(b) }

func fill(b []byte, seed int) {
	for i := range b {
		b[i] = byte(seed + i)
	}
}

var kept []byte
var keptAll [][]byte

func remember(b []byte) { kept = b }

// ---- eligible: fresh copy into a fixed array of slots, read-only readers.

type Fresh struct{ slots [8][]byte }

func (c *Fresh) PutFresh(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *Fresh) SumFresh(i int) int {
	t := 0
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t + len(c.slots[i])
}

// A fresh value that is only partly written still gets a fresh allocation.
func (c *Fresh) PutFilled(i, n, seed int) {
	d := make([]byte, n)
	fill(d, seed)
	c.slots[i] = d
}

// A value copied out with append(nil, ...) is exclusive and fully written.
type Appended struct{ slots [4][]byte }

func (c *Appended) PutAppended(i int, input []byte) {
	c.slots[i] = append([]byte(nil), input...)
}

func (c *Appended) LenAppended(i int) int { return len(c.slots[i]) }

// A package-level table is a persistent root too.
var table [4][]byte

func PutTable(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	table[i] = d
}

func SumTable(i int) int { return consume(table[i]) }

// A read of the old value that is finished before the store does not block.
type Before struct{ slots [4][]byte }

func (c *Before) PutAfterRead(i int, input []byte) int {
	n := consume(c.slots[i])
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
	return n
}

// ---- borrowed: assignment alone does not give the cache ownership.

type Borrowed struct{ slots [4][]byte }

func (c *Borrowed) PutBorrowed(i int, input []byte) { c.slots[i] = input }

func (c *Borrowed) LenBorrowed(i int) int { return len(c.slots[i]) }

// ---- returned alias: a reader hands slot content to the caller.

type Returned struct{ slots [4][]byte }

func (c *Returned) PutReturned(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *Returned) GetReturned(i int) []byte { return c.slots[i] }

// ---- surviving reader: the old value is used after the replacement.

type Survivor struct{ slots [4][]byte }

func (c *Survivor) PutSurvivor(i int, input []byte) int {
	old := c.slots[i]
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
	return consume(old)
}

// ---- ranging over the slots by index copies nothing; ranging by value
// copies the headers.

type Ranged struct{ slots [4][]byte }

func (c *Ranged) PutRanged(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *Ranged) CountRanged() int {
	n := 0
	for i := range c.slots {
		n += len(c.slots[i])
	}
	return n
}

type ValueRanged struct{ slots [4][]byte }

func (c *ValueRanged) PutValueRanged(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *ValueRanged) CountValueRanged() int {
	n := 0
	for _, v := range c.slots {
		n += len(v)
	}
	return n
}

// ---- a nil check of a slot reads only the header.

type NilChecked struct{ slots [4][]byte }

func (c *NilChecked) PutNilChecked(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *NilChecked) HasNilChecked(i int) bool { return c.slots[i] != nil }

// ---- surviving reader across a call: the store happens in a callee.

type Indirect struct{ slots [4][]byte }

func (c *Indirect) PutIndirect(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *Indirect) ReplaceIndirect(i int, input []byte) int {
	old := c.slots[i]
	c.PutIndirect(i, input)
	return consume(old)
}

// ---- surviving interior alias: a subslice outlives the replacement.

type Interior struct{ slots [4][]byte }

func (c *Interior) PutInterior(i int, input []byte) {
	header := c.slots[i][:0]
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
	remember(header)
}

// ---- lock-protected retrieval does not bound the reader's lifetime.

type Locked struct {
	mu    sync.RWMutex
	slots [4][]byte
}

func (c *Locked) PutLocked(i int, input []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *Locked) GetLocked(i int) []byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.slots[i]
}

// A lock-protected cache whose readers copy out under the lock is eligible
// when nothing runs concurrently, and records the lock as a fact.
type LockedCopy struct {
	mu    sync.Mutex
	slots [4][]byte
}

func (c *LockedCopy) PutLockedCopy(i int, input []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *LockedCopy) CopyOut(i int) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]byte, len(c.slots[i]))
	copy(out, c.slots[i])
	return out
}

// ---- observable capacity.

type Capped struct{ slots [4][]byte }

func (c *Capped) PutCapped(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *Capped) CapOf(i int) int { return cap(c.slots[i]) }

// ---- unsupported slot identity.

type Sliced struct{ slots [][]byte }

func (c *Sliced) PutSliced(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

type Mapped struct{ entries map[int][]byte }

func (c *Mapped) PutMapped(k int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.entries[k] = d
}

func (c *Mapped) DropMapped(k int) { delete(c.entries, k) }

func (c *Mapped) SizeMapped(k int) int { return len(c.entries[k]) }

// ---- eviction.

type Evicting struct{ slots [4][]byte }

func (c *Evicting) EvictOne(i int) { c.slots[i] = nil }

func (c *Evicting) PutEvicting(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

// ---- the container itself escapes or is copied.

type Escaping struct{ slots [4][]byte }

func (c *Escaping) PutEscaping(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *Escaping) All() *[4][]byte { return &c.slots }

type Copied struct{ slots [4][]byte }

func (c *Copied) PutCopied(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *Copied) Snapshot() Copied { return *c }

// ---- the stored value is also kept elsewhere.

type Aliased struct{ slots [4][]byte }

func (c *Aliased) PutAliased(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
	keptAll = append(keptAll, d)
}

// ---- concurrent access.

type Shared struct{ slots [4][]byte }

func (c *Shared) PutShared(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *Shared) LenShared(i int) int { return len(c.slots[i]) }

func runShared(c *Shared) {
	done := make(chan bool)
	go func() {
		c.PutShared(1, []byte("x"))
		done <- true
	}()
	c.LenShared(1)
	<-done
}

// ---- elements that contain pointers.

type Pointers struct{ slots [4][]*int }

func (c *Pointers) PutPointers(i int, n int) {
	d := make([]*int, n)
	c.slots[i] = d
}

func main() {
	var f Fresh
	f.PutFresh(1, []byte("abc"))
	f.PutFilled(2, 4, 1)
	var a Appended
	a.PutAppended(0, []byte("xy"))
	var b Before
	b.PutAfterRead(0, []byte("q"))
	var bo Borrowed
	bo.PutBorrowed(0, []byte("z"))
	var r Returned
	r.PutReturned(0, []byte("r"))
	var s Survivor
	s.PutSurvivor(0, []byte("s"))
	var nc NilChecked
	nc.PutNilChecked(0, []byte("n"))
	var rg Ranged
	rg.PutRanged(0, []byte("r"))
	var vr ValueRanged
	vr.PutValueRanged(0, []byte("v"))
	var ind Indirect
	ind.PutIndirect(0, []byte("i"))
	ind.ReplaceIndirect(0, []byte("j"))
	var in Interior
	in.PutInterior(0, []byte("ab"))
	var l Locked
	l.PutLocked(0, []byte("l"))
	var lc LockedCopy
	lc.PutLockedCopy(0, []byte("c"))
	var cp Capped
	cp.PutCapped(0, []byte("c"))
	sl := Sliced{slots: make([][]byte, 2)}
	sl.PutSliced(0, []byte("s"))
	m := Mapped{entries: map[int][]byte{}}
	m.PutMapped(1, []byte("m"))
	m.DropMapped(1)
	var e Evicting
	e.PutEvicting(0, []byte("e"))
	e.EvictOne(0)
	var x Escaping
	x.PutEscaping(0, []byte("x"))
	var co Copied
	co.PutCopied(0, []byte("c"))
	var al Aliased
	al.PutAliased(0, []byte("a"))
	var sh Shared
	runShared(&sh)
	var p Pointers
	p.PutPointers(0, 2)
	PutTable(0, []byte("t"))
	fmt.Println(nc.HasNilChecked(0), rg.CountRanged(), vr.CountValueRanged(), f.SumFresh(1), a.LenAppended(0), SumTable(0), bo.LenBorrowed(0), len(r.GetReturned(0)), len(l.GetLocked(0)), len(lc.CopyOut(0)), cp.CapOf(0), m.SizeMapped(1), len(x.All()), len(co.Snapshot().slots))
}
