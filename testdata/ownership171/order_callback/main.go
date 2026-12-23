package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) with(f func()) string {
	old := c.slots[0]
	f()
	return string(old)
}

func main() {
	c := &cache{}
	c.put(0, []byte("aaaa"))
	fmt.Println(c.with(func() { c.put(0, []byte("bbbb")) }))
}
