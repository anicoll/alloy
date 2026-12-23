// gx_slots_fnfield_safe: the array of slots is assigned from a function result with fresh, distinct values.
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

type page struct {
	id    int
	parts [4][]byte
}

func load() page {
	p := page{id: 1}
	for i := range p.parts {
		p.parts[i] = []byte("first value")
	}
	return p
}

func main() {
	c := &cacheFnfield{}
	c.slots = load().parts
	c.Put(0, []byte("second"))
	fmt.Println(c.Sum(0), c.Sum(1))
}
