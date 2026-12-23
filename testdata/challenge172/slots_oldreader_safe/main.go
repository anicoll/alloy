// slots_oldreader_safe: one byte of the old value is read before the replacement.
package main

import "fmt"

type store struct {
	slots [3][]byte
}

func (c *store) Put(i int, in []byte) byte {
	old := first(c.slots[i])
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
	return old
}

func first(b []byte) byte {
	if len(b) == 0 {
		return 0
	}
	return b[0]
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
	fmt.Println(c.Put(0, []byte("bbbb")))
	fmt.Println(c.Sum(0))
}
