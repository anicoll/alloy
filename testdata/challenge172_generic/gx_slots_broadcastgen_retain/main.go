// gx_slots_broadcastgen_retain: one buffer is stored in every slot by a generic helper.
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

func setAll[E any](dst *[4]E, v E) {
	for i := range dst {
		dst[i] = v
	}
}

func main() {
	c := &cache{}
	setAll(&c.slots, []byte("first value"))
	c.Put(0, []byte("second"))
	fmt.Println(c.Sum(0), string(c.slots[1]))
}
