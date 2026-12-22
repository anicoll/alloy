package main

import "time"

func f(ch chan int) {
	b := make([]byte, 4)
	switch {
	default:
		b := make([]byte, 1)
		_ = b
	}
	go func() {
		_ = b[0]
		ch <- 1
	}()
	time.Sleep(100 * time.Millisecond)
}

func main() {
	f(make(chan int, 1))
}
