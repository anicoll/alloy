package main

import "time"

func main() {
	b := make([]byte, 4)
	ch := make(chan int, 2)
	switch {
	default:
		ch <- 0
	}
	go func() {
		_ = b[0]
		ch <- 1
	}()
	time.Sleep(100 * time.Millisecond)
	<-ch // receives 0: no happens-before with the goroutine
}
