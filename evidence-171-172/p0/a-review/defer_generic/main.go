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
type closer interface{ Close() }
type cl[T any] struct{ out *[]byte }
func (x cl[T]) Close() { *x.out = g[0] }
var g [4][]byte
func gput(i int, v []byte) { d := make([]byte, len(v)); copy(d, v); g[i] = d }
func main() { var o []byte; gput(0, []byte("aaaa")); var c closer = cl[int]{&o}; c.Close(); gput(0, []byte("bbbb")); fmt.Println(string(o)) }
