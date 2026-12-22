package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

var c cache

type getter interface{ get() []byte }
type t struct{}

func (t) get() []byte { return c.slots[0] }

func main() {
	c.put(0, []byte("aaaa"))
	var g getter = t{}
	old := g.get()
	c.put(0, []byte("bbbb"))
	fmt.Println(string(old))
}
