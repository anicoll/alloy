// gx_slots_broadcast_retain: one buffer is stored in every slot by a loop.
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

func (c *cache) Fill(v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	for i := range c.slots {
		c.slots[i] = d
	}
}

func main() {
	c := &cache{}
	c.Fill([]byte("first value"))
	c.Put(0, []byte("second"))
	fmt.Println(c.Sum(0), string(c.slots[1]))
}
