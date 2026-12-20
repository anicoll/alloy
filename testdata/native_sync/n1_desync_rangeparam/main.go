package main

import "time"

type W struct{ ch chan int }

func consume(ch chan int) {
	for v := range ch { _ = v; return }
}

func main() {
	a := make([]byte, 64)
	ka := a
	w := &W{ch: make(chan int, 2)}
	ch := w.ch
	go func() {
		_ = ka[0]
		ch <- 1
	}()
	time.Sleep(50 * time.Millisecond)
	go func() { consume(ch) }()
	time.Sleep(50 * time.Millisecond)
	go func() { ch <- 2 }()
	time.Sleep(50 * time.Millisecond)
	<-ch
	a = nil
	time.Sleep(10 * time.Millisecond)
}
