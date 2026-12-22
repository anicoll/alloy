package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) size(i int) int { return len(c.slots[i]) }

func main() {
	c := &cache{}
	c.put(0, []byte("aaaa"))
	c.put(0, []byte("bbbb"))
	fmt.Println(c.size(0))
}
