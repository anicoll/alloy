// gx_slots_swap_retain: a generic swap exchanges a slot with a caller variable.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheSwap struct{ slots [4][]byte }

func (c *cacheSwap) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheSwap) Sum(i int) int { return tally(c.slots[i]) }

func swap[T any](a, b *T) { *a, *b = *b, *a }

func main() {
	c := &cacheSwap{}
	c.Put(0, []byte("first value"))
	mine := []byte("caller bytes")
	spare := mine
	swap(&c.slots[0], &spare)
	c.Put(0, []byte("second"))
	fmt.Println(string(mine), string(spare), c.Sum(0))
}
