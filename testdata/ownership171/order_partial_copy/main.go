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

func (c *cache) trim(i, n int) { o := c.slots[i]; d := make([]byte, n); copy(d, o); c.slots[i] = d }
func main()                    { c := &cache{}; c.put(0, []byte("abcd")); c.trim(0, 2); fmt.Println(string(c.slots[0])) }
