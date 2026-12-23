// slots_snapglobal_retain: the container is copied into a package variable.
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

var saved struct{ last store }

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	saved.last = *c
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(saved.last.slots[0]))
	fmt.Println(c.Sum(0))
}
