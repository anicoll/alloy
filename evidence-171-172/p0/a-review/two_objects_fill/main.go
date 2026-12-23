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
func mk(a []*cache, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	for _, c := range a { c.slots[0] = d }
}
func main() { a := []*cache{{}, {}}; mk(a, []byte("aaaa")); a[0].put(0, []byte("bbbb")); fmt.Println(a[0].show(0), a[1].show(0)) }
