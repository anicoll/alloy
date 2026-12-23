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
var g [4][]byte
func gput(i int, v []byte) { d := make([]byte, len(v)); copy(d, v); g[i] = d }
type dst interface{ lend([]byte) }
type t[T any] struct{}
func (t[T]) lend(b []byte) { g[0] = b }
func main() { b := []byte("aaaa"); var s dst = t[int]{}; s.lend(b); gput(0, []byte("bbbb")); fmt.Println(string(b)) }
