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
func (c *cache) twice(v []byte) { d := make([]byte, len(v)); copy(d, v); i := 0
again:
	c.slots[i] = d
	i++
	if i < 2 { goto again } }
func main() { var c cache; c.twice([]byte("aaaa")); c.put(0, []byte("bbbb")); fmt.Println(c.show(0), c.show(1)) }
