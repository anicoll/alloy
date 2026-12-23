// gx_slots_testonly_retain: only the test file holds an old slot value.
package cache

// Cache owns four byte values.
type Cache struct{ slots [4][]byte }

// Put stores a copy of v.
func (c *Cache) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

// New returns a cache with one filled slot, replaced once.
func New(v []byte) *Cache {
	c := &Cache{}
	c.Put(0, v)
	c.Put(0, v)
	return c
}

// Len is the only reader outside the tests.
func (c *Cache) Len(i int) int { return len(c.slots[i]) }
