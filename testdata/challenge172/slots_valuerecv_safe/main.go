// slots_valuerecv_safe: as slots_valuerecv_retain, but the bytes are copied to a
// string before the slot is replaced.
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

func (c store) First() []byte { return c.slots[0] }

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	held := string(c.First())
	c.Put(0, []byte("bbbb"))
	fmt.Println(held)
	fmt.Println(c.Sum(0))
}
