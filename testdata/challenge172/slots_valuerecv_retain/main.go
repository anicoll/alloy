// slots_valuerecv_retain: a method with a value receiver returns a slot value.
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
	held := c.First()
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(held))
	fmt.Println(c.Sum(0))
}
