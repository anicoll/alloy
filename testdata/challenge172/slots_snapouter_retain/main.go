// slots_snapouter_retain: a struct that contains the container is copied.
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

type outer struct {
	id int
	in store
}

func main() {
	o := &outer{id: 1}
	c := &o.in
	c.Put(0, []byte("aaaaaa"))
	snap := *o
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(snap.in.slots[0]))
	fmt.Println(c.Sum(0))
}
