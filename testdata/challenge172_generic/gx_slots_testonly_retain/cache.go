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

// Len is the only reader outside the tests.
func (c *Cache) Len(i int) int { return len(c.slots[i]) }
