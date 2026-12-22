package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func main() {
	c := &cache{}
	v := []byte("aaaa")
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[0] = d
	c.put(0, []byte("bbbb"))
	fmt.Println(string(d))
}
