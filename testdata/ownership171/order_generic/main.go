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

func hold[T any](c *cache, f func(T), v T) string { o := c.slots[0]; f(v); return string(o) }
func main()                                       { c := &cache{}; c.put(0, a); fmt.Println(hold(c, func(x []byte) { c.put(0, x) }, b)) }
