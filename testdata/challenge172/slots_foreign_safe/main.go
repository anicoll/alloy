// slots_foreign_safe: Adopt stores a copy of the caller slice.
package main

import "fmt"

type store struct {
	slots [3][]byte
}

func (c *store) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *store) Sum(i int) int {
	t := 0
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t
}

func (c *store) Adopt(i int, b []byte) {
	d := make([]byte, len(b))
	copy(d, b)
	c.slots[i] = d
}

func main() {
	c := &store{}
	mine := []byte("mine")
	c.Adopt(0, mine)
	c.Put(0, []byte("ours"))
	fmt.Println(string(mine))
	fmt.Println(c.Sum(0))
}
