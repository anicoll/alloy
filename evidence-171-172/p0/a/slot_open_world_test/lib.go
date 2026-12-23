package slottest

type Cache struct{ slots [4][]byte }

func (c *Cache) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *Cache) Get(i int) []byte { return c.slots[i] }

func Fill(c *Cache, v []byte) { c.Put(0, v) }
