package main

import "fmt"

type Sink interface{ Keep(b []byte) }
type Drop struct{}

func (Drop) Keep(b []byte) {}

type Hold struct{ all [][]byte }

func (h *Hold) Keep(b []byte) { h.all = append(h.all, b) }

func Outer[T Sink](t T, n int) {
	f := func() {
		for i := 0; i < n; i++ {
			buf := make([]byte, 4)
			buf[0] = byte('a' + i)
			t.Keep(buf)
		}
	}
	f()
}

func main() {
	Outer(Drop{}, 3)
	h := &Hold{}
	Outer(h, 3)
	fmt.Printf("%q\n", h.all)
}
