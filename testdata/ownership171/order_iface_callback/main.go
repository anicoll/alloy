package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

var c cache

type t struct{}

func (t) String() string { c.put(0, []byte("bbbb")); return "x" }

func main() {
	c.put(0, []byte("aaaa"))
	old := c.slots[0]
	fmt.Println(t{})
	fmt.Println(string(old))
}
