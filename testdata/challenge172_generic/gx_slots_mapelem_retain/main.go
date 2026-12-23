// gx_slots_mapelem_retain: the array of slots is assigned from a map element.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheMapelem struct{ slots [4][]byte }

func (c *cacheMapelem) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheMapelem) Sum(i int) int { return tally(c.slots[i]) }

func main() {
	saved := map[string][4][]byte{"a": {[]byte("first value")}}
	c := &cacheMapelem{}
	c.slots = saved["a"]
	c.Put(0, []byte("second"))
	fmt.Println(string(saved["a"][0]), c.Sum(0))
}
