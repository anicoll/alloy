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
func (c *cache) pad(i int, v []byte) { old := c.slots[i]; d := make([]byte, len(v)); copy(d, v); copy(d, old); c.slots[i] = d }
func main() { var c cache; c.put(0, []byte("abcdef")); c.pad(0, []byte("ZZZZ")); fmt.Printf("%q\n", c.show(0)) }
