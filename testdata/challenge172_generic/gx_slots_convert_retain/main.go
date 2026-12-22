// gx_slots_convert_retain: the array of slots is assigned from a conversion.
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

type table [4][]byte

func main() {
	t := table{[]byte("first value"), []byte("other")}
	c := &cache{}
	c.slots = [4][]byte(t)
	c.Put(0, []byte("second"))
	fmt.Println(string(t[0]), c.Sum(0), c.Sum(1))
}
