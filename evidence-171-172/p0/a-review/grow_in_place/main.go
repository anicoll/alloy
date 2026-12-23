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
func (c *cache) set(i int, v []byte) {
	n := len(v)
	old := c.slots[i]
	d := make([]byte, n)
	copy(d, old)
	c.slots[i] = d
}
func main() { var c cache; c.put(0, []byte("abcdef")); c.set(0, []byte("xyz")); fmt.Printf("%q\n", c.show(0)) }
