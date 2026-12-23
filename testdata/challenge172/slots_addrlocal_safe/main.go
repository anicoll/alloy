// slots_addrlocal_safe: a local pointer to a slot is used for a length.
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
	p := &c.slots[0]
	n := len(*p)
	c.Put(0, []byte("bbbb"))
	fmt.Println(n)
	fmt.Println(c.Sum(0))
}
