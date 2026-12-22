package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func main() {
	p := &cache{}
	p.put(0, []byte("aaaa"))
	snap := *p
	p.put(0, []byte("bbbb"))
	fmt.Println(string(snap.slots[0]))
}
