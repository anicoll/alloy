// gx_slots_ifaceget_retain: the reader is called only through an interface.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheIfaceget struct{ slots [4][]byte }

func (c *cacheIfaceget) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheIfaceget) Sum(i int) int { return tally(c.slots[i]) }

func (c *cacheIfaceget) Get(i int) []byte { return c.slots[i] }

type getter interface{ Get(i int) []byte }

func main() {
	c := &cacheIfaceget{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	var g getter = c
	old := g.Get(0)
	c.Put(0, []byte("second"))
	fmt.Println(string(old), string(g.Get(0)))
}
