// gx_slots_iter_retain: an iterator method yields the slot values.
package main

import (
	"fmt"
	"iter"
)

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheIter struct{ slots [4][]byte }

func (c *cacheIter) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheIter) Sum(i int) int { return tally(c.slots[i]) }

func (c *cacheIter) All() iter.Seq2[int, []byte] {
	return func(yield func(int, []byte) bool) {
		for i, v := range c.slots {
			if !yield(i, v) {
				return
			}
		}
	}
}

func main() {
	c := &cacheIter{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	var kept [][]byte
	for _, v := range c.All() {
		kept = append(kept, v)
	}
	c.Put(0, []byte("second"))
	fmt.Println(string(kept[0]), c.Sum(0))
}
