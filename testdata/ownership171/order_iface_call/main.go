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

var c cache

type doer interface{ do() }
type t struct{}

func (t) do()    { c.put(0, b) }
func pick() doer { return t{} }
func main()      { c.put(0, a); o := c.slots[0]; pick().do(); fmt.Println(string(o)) }
