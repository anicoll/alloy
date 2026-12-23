package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) show(i int) string { return string(c.slots[i]) }

func sink(b []byte) (n int) {
	for _, x := range b {
		n = n*31 + int(x)
	}
	return n
}
func (c *cache) both(v []byte, two bool) { d := make([]byte, len(v)); copy(d, v); for i := 0; i < 1 || (two && i < 2); i++ { c.slots[i] = d } }
func main() { var c cache; c.both([]byte("aaaa"), true); c.put(1, []byte("bbbb")); fmt.Println(c.show(0), c.show(1)) }
