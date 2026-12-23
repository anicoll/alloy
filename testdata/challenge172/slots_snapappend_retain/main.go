// slots_snapappend_retain: copies of the container are appended to a history.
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
	var history []store
	history = append(history, *c)
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(history[0].slots[0]))
	fmt.Println(c.Sum(0))
}
