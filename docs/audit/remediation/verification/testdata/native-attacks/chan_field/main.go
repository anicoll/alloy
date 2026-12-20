package main

import "time"

type W struct{ done chan int }

func main() {
	a := make([]byte, 64)
	ka := a
	w := &W{done: make(chan int)}
	go func() {
		_ = ka[0]
		w.done <- 1
	}()
	<-w.done
	a = nil
	time.Sleep(10 * time.Millisecond)
}
