package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

var sink *[]byte

func main() {
	c := &cache{}
	c.put(0, []byte("aaaa"))
	sink = &c.slots[0]
	old := *sink
	c.put(0, []byte("bbbb"))
	fmt.Println(string(old))
}
