package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func main() {
	xs := make([]cache, 1)
	xs[0].put(0, []byte("aaaa"))
	ys := append([]cache(nil), xs...)
	xs[0].put(0, []byte("bbbb"))
	for i := range ys {
		fmt.Println(string(ys[i].slots[0]))
	}
}
