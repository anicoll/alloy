package main

import "fmt"

type Sink interface{ Keep(b []byte) }
type Drop struct{}

func (Drop) Keep(b []byte) {}

type Hold struct{ all [][]byte }

func (h *Hold) Keep(b []byte) { h.all = append(h.all, b) }

type Runner[T Sink] struct{ t T }

func (r *Runner[T]) Run(n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		buf[0] = byte('a' + i)
		r.t.Keep(buf)
	}
}

func main() {
	(&Runner[Drop]{}).Run(3)
	h := &Hold{}
	(&Runner[*Hold]{h}).Run(3)
	fmt.Printf("%q\n", h.all)
}
