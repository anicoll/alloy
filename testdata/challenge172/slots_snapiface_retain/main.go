// slots_snapiface_retain: a copy of the container is boxed in an interface.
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
	var v any = *c
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(v.(store).slots[0]))
	fmt.Println(c.Sum(0))
}
