// slots_subslice_retain: a reader stores a tail of the slot value.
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

var tail []byte

func (c *store) Peek(i int) { tail = c.slots[i][2:] }

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	c.Peek(0)
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(tail))
	fmt.Println(c.Sum(0))
}
