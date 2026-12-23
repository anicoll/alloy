// slots_address_safe: the address of a counter beside the slots is published.
package main

import "fmt"

type store struct {
	slots [3][]byte
	hits  int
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

var published *int

func (c *store) Publish() { published = &c.hits }

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	c.Publish()
	c.hits++
	c.Put(0, []byte("bbbb"))
	fmt.Println(*published)
	fmt.Println(c.Sum(0))
}
