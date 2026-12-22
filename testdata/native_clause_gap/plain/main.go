package main

import "time"

func main() {
	ch := make(chan int, 2)
	switch {
	default:
		ch <- 0
	}
	time.Sleep(time.Millisecond)
}
