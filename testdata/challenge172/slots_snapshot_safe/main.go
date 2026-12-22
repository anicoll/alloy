// slots_snapshot_safe: a counter of the container is copied.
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

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	c.hits = 5
	snap := c.hits
	c.Put(0, []byte("bbbb"))
	fmt.Println(snap)
	fmt.Println(c.Sum(0))
}
