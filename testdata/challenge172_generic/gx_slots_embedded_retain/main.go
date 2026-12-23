// gx_slots_embedded_retain: the reader is promoted through an embedded pointer and called by interface.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheEmbedded struct{ slots [4][]byte }

func (c *cacheEmbedded) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheEmbedded) Sum(i int) int { return tally(c.slots[i]) }

func (c *cacheEmbedded) Get(i int) []byte { return c.slots[i] }

type front struct {
	*cacheEmbedded
	hits int
}

type getter interface{ Get(i int) []byte }

func read(g getter) []byte { return g.Get(0) }

func main() {
	c := &cacheEmbedded{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	old := read(front{cacheEmbedded: c})
	c.Put(0, []byte("second"))
	fmt.Println(string(old), c.Sum(0))
}
