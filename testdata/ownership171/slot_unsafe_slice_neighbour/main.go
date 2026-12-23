package main

import (
	"fmt"
	"unsafe"
)

type cache struct {
	first []byte
	slots [2][]byte
}

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func main() {
	c := &cache{}
	c.put(0, []byte("aaaa"))
	s := unsafe.Slice(&c.first, 3)[1]
	c.put(0, []byte("bbbb"))
	fmt.Println(string(s))
}
