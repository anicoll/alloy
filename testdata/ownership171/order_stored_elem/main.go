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

func main() {
	c := &cache{}
	d := make([]byte, len(a))
	copy(d, a)
	q := &d[2]
	c.slots[1] = d
	c.put(1, b)
	fmt.Println(string(*q))
}
