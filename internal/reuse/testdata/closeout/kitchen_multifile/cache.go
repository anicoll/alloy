package main

// Put stores a fresh copy; nothing but Sum reads a slot, and Sum only reads.
func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Cache) Sum(i int) int {
	t := len(c.slots[i])
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t
}
