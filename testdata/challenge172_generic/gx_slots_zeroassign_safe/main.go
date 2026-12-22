// gx_slots_zeroassign_safe: the array of slots is reset to its zero value between uses.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheZeroassign struct{ slots [4][]byte }

func (c *cacheZeroassign) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheZeroassign) Sum(i int) int { return tally(c.slots[i]) }

func main() {
	c := &cacheZeroassign{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	c.slots = [4][]byte{}
	fmt.Println(c.Sum(0))
	c.Put(0, []byte("second"))
	c.Put(0, []byte("third"))
	fmt.Println(c.Sum(0))
}
