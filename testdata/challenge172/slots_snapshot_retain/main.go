// slots_snapshot_retain: the whole container is copied by value.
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
	snap := *c
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(snap.slots[0]))
	fmt.Println(c.Sum(0))
}
