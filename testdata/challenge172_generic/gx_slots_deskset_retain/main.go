// gx_slots_deskset_retain: a second type stores the caller's slice in a slot, called by interface.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheDeskset struct{ slots [4][]byte }

func (c *cacheDeskset) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheDeskset) Sum(i int) int { return tally(c.slots[i]) }

// desk is not the cacheDeskset itself; it only refers to it.
type desk struct{ c *cacheDeskset }

func (d desk) Lend(i int, v []byte) { d.c.slots[i] = v }

type lender interface{ Lend(i int, v []byte) }

func main() {
	c := &cacheDeskset{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	mine := []byte("caller bytes")
	var l lender = desk{c}
	l.Lend(0, mine)
	c.Put(0, []byte("second"))
	fmt.Println(string(mine), c.Sum(0))
}
