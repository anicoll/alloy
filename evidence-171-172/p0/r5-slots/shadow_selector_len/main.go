package main

import "fmt"

type cache struct{ slots [2][]byte }

func (c *cache) put(i int, buf []byte) {
	if len(buf) > 0 {
		buf := make([]byte, len(buf))
		copy(buf, buf)
		c.slots[i] = buf
	}
}

func main() {
	c := &cache{}
	c.put(0, []byte("aaaa"))
	c.slots[0][2] = 'z'
	c.put(0, []byte("bbbb"))
	fmt.Printf("%q\n", string(c.slots[0]))
}
