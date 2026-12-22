package main

import (
	"fmt"
	"sort"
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

type by []int

func (x by) Len() int           { return len(x) }
func (x by) Less(i, j int) bool { c.put(0, b); return x[i] < x[j] }
func (x by) Swap(i, j int)      { x[i], x[j] = x[j], x[i] }
func main()                     { c.put(0, a); o := c.slots[0]; sort.Sort(by{3, 1, 2}); fmt.Println(string(o)) }
