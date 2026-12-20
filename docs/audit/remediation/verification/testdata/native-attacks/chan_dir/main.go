package main

import "time"

func producer(out chan<- int, p []byte) {
	_ = p[0]
	out <- 1
}

func main() {
	a := make([]byte, 64)
	ka := a
	ch := make(chan int)
	go producer(ch, ka)
	var in <-chan int = ch
	<-in
	a = nil
	time.Sleep(10 * time.Millisecond)
}
