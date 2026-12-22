// gx_slots_slicetoarray_retain: the array of slots is assigned from a slice converted to an array.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheSlicetoarray struct{ slots [4][]byte }

func (c *cacheSlicetoarray) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheSlicetoarray) Sum(i int) int { return tally(c.slots[i]) }

func main() {
	parts := [][]byte{[]byte("first value"), []byte("b"), []byte("c"), []byte("d")}
	c := &cacheSlicetoarray{}
	c.slots = [4][]byte(parts)
	c.Put(0, []byte("second"))
	fmt.Println(string(parts[0]), c.Sum(0), c.Sum(1))
}
