package main

import "time"

func main() {
	ch := make(chan int, 2)
	n := 0
again:
	n++
	switch {
	default:
		ch <- 0
	}
	if n < 2 {
		goto again // its clauses stay unobserved
	}
	time.Sleep(time.Millisecond)
}
