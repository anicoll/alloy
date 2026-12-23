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
type src interface{ get() []byte }
type t[T any] struct{}
func (t[T]) get() []byte { return g[0] }
type u struct{ t[int] }
func main() { var s src = u{}; gput(0, []byte("aaaa")); old := s.get(); gput(0, []byte("bbbb")); fmt.Println(string(old)) }
