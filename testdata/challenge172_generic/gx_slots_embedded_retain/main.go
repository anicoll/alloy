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

type cache struct{ slots [4][]byte }

func (c *cache) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) Sum(i int) int { return tally(c.slots[i]) }

func (c *cache) Get(i int) []byte { return c.slots[i] }

type front struct {
	*cache
	hits int
}

type getter interface{ Get(i int) []byte }

func read(g getter) []byte { return g.Get(0) }

func main() {
	c := &cache{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	old := read(front{cache: c})
	c.Put(0, []byte("second"))
	fmt.Println(string(old), c.Sum(0))
}
