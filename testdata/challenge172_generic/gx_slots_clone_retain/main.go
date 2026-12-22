// gx_slots_clone_retain: slices.Clone copies the headers of the slots.
package main

import (
	"fmt"
	"slices"
)

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheClone struct{ slots [4][]byte }

func (c *cacheClone) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheClone) Sum(i int) int { return tally(c.slots[i]) }

func main() {
	c := &cacheClone{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	old := slices.Clone(c.slots[:])
	c.Put(0, []byte("second"))
	fmt.Println(string(old[0]), c.Sum(0))
}
