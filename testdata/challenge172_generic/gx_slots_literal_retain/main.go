// gx_slots_literal_retain: a composite literal puts one slice in two slots.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheLiteral struct{ slots [4][]byte }

func (c *cacheLiteral) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheLiteral) Sum(i int) int { return tally(c.slots[i]) }

func main() {
	blank := []byte("-----------")
	c := &cacheLiteral{slots: [4][]byte{blank, blank}}
	c.Put(0, []byte("second"))
	fmt.Println(string(c.slots[1]), c.Sum(0))
}
