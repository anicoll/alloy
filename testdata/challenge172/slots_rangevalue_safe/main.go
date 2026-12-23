// slots_rangevalue_safe: as slots_rangevalue_retain, but the loop keeps a string.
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
	var held string
	for i, v := range c.slots {
		if i == 0 {
			held = string(v)
		}
	}
	c.Put(0, []byte("bbbb"))
	fmt.Println(held)
	fmt.Println(c.Sum(0))
}
