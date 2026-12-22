// gx_slots_literal_safe: a composite literal fills the slots with distinct fresh values.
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

func main() {
	c := &cache{slots: [4][]byte{[]byte("first value"), []byte("first value")}}
	c.Put(0, []byte("second"))
	fmt.Println(c.Sum(0), c.Sum(1))
}
