// gx_slots_outer_retain: the struct that holds the slots is itself a field, assigned from another value.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheOuter struct{ slots [4][]byte }

func (c *cacheOuter) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheOuter) Sum(i int) int { return tally(c.slots[i]) }

type owner struct {
	id int
	c  cacheOuter
}

func main() {
	spare := &owner{id: 1}
	spare.c.Put(0, []byte("first value"))
	live := &owner{id: 2}
	live.c = spare.c
	live.c.Put(0, []byte("second"))
	fmt.Println(string(spare.c.slots[0]), live.c.Sum(0))
}
