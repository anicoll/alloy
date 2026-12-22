// gx_slots_desk_retain: the reader is a method of a second type that is called by interface.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheDesk struct{ slots [4][]byte }

func (c *cacheDesk) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheDesk) Sum(i int) int { return tally(c.slots[i]) }

// desk is not the cacheDesk itself; it only refers to it.
type desk struct{ c *cacheDesk }

func (d desk) Peek(i int) []byte { return d.c.slots[i] }

type peeker interface{ Peek(i int) []byte }

func main() {
	c := &cacheDesk{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	var p peeker = desk{c}
	old := p.Peek(0)
	c.Put(0, []byte("second"))
	fmt.Println(string(old), c.Sum(0))
}
