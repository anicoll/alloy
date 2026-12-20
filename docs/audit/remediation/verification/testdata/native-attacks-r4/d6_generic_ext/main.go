package main

import (
	"slices"
	"time"
	"iter"
)

type T struct{ n int }

func seq(c chan int) iter.Seq[int] { return func(y func(int) bool) { for v := range c { if !y(v) { return } } } }

func main() {
	a := &T{1}
	done := make(chan int, 1)
	go func() { _ = a.n; done <- 1; close(done) }()
	_ = slices.Collect(seq(done))
	a = nil
	time.Sleep(10 * time.Millisecond)
}
