// gx_slots_fnfield_retain: the array of slots is assigned from a field of a function result.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheFnfield struct{ slots [4][]byte }

func (c *cacheFnfield) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheFnfield) Sum(i int) int { return tally(c.slots[i]) }

var kept = []byte("first value")

type page struct {
	id    int
	parts [4][]byte
}

func load() page { return page{id: 1, parts: [4][]byte{kept}} }

func main() {
	c := &cacheFnfield{}
	c.slots = load().parts
	c.Put(0, []byte("second"))
	fmt.Println(string(kept), c.Sum(0))
}
