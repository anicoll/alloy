// Package lru is a small cache with a fixed number of entries.
package lru

type Cache struct {
	entries [2][]byte
}

func (c *Cache) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.entries[i] = d
}

// New returns an empty cache.
func New() *Cache { return &Cache{} }

// Peek returns entry i without copying it.
func (c *Cache) Peek(i int) []byte { return c.entries[i] }
