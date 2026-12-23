// slots_arraycopy_safe: a copy of the slot array is read before the replacement.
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

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	a := c.slots
	fmt.Println(string(a[0]))
	c.Put(0, []byte("bbbb"))
	fmt.Println(c.Sum(0))
}
