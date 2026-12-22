// gx_slots_identity_retain: a generic identity function returns the array of slots.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheIdentity struct{ slots [4][]byte }

func (c *cacheIdentity) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheIdentity) Sum(i int) int { return tally(c.slots[i]) }

func same[T any](v T) T { return v }

func main() {
	c := &cacheIdentity{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	snap := same(c.slots)
	c.Put(0, []byte("second"))
	fmt.Println(string(snap[0]), c.Sum(0))
}
