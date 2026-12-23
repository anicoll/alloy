// slots_snapreturn_retain: a method returns the container by value.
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

func (c *store) Snap() store { return *c }

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	snap := c.Snap()
	held := snap.slots[0]
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(held))
	fmt.Println(c.Sum(0))
}
