package main

import (
	"fmt"
)

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) sum(i int) int {
	t := 0
	for _, b := range c.slots[i] {
		t = t*31 + int(b)
	}
	return t
}

var a, b = []byte("aaaa"), []byte("bbbb")

func str(p []byte) string { return string(p) }

func (c *cache) set(i int, v, w []byte) byte {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
	e := make([]byte, len(w))
	copy(e, w)
	c.slots[i] = e
	return d[0]
}
func main() { c := &cache{}; fmt.Println(c.set(0, a, b)) }
