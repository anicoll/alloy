package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

type outer struct{ c cache }

func main() {
	var o outer
	o.c.put(0, []byte("aaaa"))
	snap := o
	o.c.put(0, []byte("bbbb"))
	fmt.Println(string(snap.c.slots[0]))
}
