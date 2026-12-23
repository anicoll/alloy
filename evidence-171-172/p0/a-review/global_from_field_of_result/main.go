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
type T struct{ a [4][]byte }
func mk(b []byte) T { var t T; t.a[0] = b; return t }
func main() { b := []byte("aaaa"); g = mk(b).a; gput(0, []byte("bbbb")); fmt.Println(string(b)) }
