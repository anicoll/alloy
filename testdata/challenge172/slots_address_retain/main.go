// slots_address_retain: the address of a slot is published; a header loaded
// through it outlives the replacement.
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

var published *[]byte

func (c *store) Publish(i int) { published = &c.slots[i] }

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	c.Publish(0)
	held := *published
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(held), string(*published))
	fmt.Println(c.Sum(0))
}
