// Package lib holds a container that only its own functions read.
package lib

type Cache struct{ slots [4][]byte }

func New() *Cache { return &Cache{} }

func (c *Cache) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *Cache) Sum(i int) int {
	t := len(c.slots[i])
	for _, b := range c.slots[i] {
		t = t*31 + int(b)
	}
	return t
}

func (c *Cache) CopyOut(dst []byte, i int) []byte { return append(dst, c.slots[i]...) }
