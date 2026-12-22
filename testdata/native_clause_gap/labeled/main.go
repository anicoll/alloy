package main

import "time"

func main() {
	b := make([]byte, 4)
	ch := make(chan int, 2)
L:
	for {
		_ = 0
		ch <- 0
		break L
	}
	go func() {
		_ = b[0]
		ch <- 1
	}()
	time.Sleep(100 * time.Millisecond)
	<-ch // receives 0: no happens-before with the goroutine
}
