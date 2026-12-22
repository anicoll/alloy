// gx_slots_ifaceset_retain: the caller's own slice enters a slot through an interface method.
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

func (c *cache) Set(i int, v []byte) { c.slots[i] = v }

type setter interface{ Set(i int, v []byte) }

func main() {
	c := &cache{}
	mine := []byte("first value")
	var s setter = c
	s.Set(0, mine)
	c.Put(0, []byte("second"))
	fmt.Println(string(mine), c.Sum(0))
}
