package main

import "fmt"

// Positive control: every instantiation of the generic loop is benign, so the
// shared rewrite is still accepted.
type Count struct{ n int }

func (c *Count) Take(b []byte) { c.n += len(b) }

type Sum struct{ n int }

func (s *Sum) Take(b []byte) {
	for _, x := range b {
		s.n += int(x)
	}
}

type Sink interface{ Take([]byte) }

func Run[S Sink](s S, n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 4)
		buf[0] = byte(i + 1)
		s.Take(buf)
	}
}

func main() {
	c, s := &Count{}, &Sum{}
	Run(c, 3)
	Run(s, 3)
	fmt.Println(c.n, s.n)
}
