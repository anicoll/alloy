// gx_slots_plain_safe: a plain fixed array of slots, no generics anywhere.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cachePlain struct{ slots [4][]byte }

func (c *cachePlain) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cachePlain) Sum(i int) int { return tally(c.slots[i]) }

func main() {
	c := &cachePlain{}
	for _, s := range []string{"generation one", "two", "three!", "", "a longer generation", "six"} {
		c.Put(1, []byte(s))
		fmt.Println(len(c.slots[1]), c.Sum(1))
	}
}
