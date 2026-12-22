package main

import "time"

func main() {
	b := make([]byte, 4)
	ch := make(chan int, 4)
	if true {
		go func() {
			_ = b[0]
			ch <- 1
		}()
	}
	time.Sleep(50 * time.Millisecond)
	go func() { <-ch }()
	time.Sleep(50 * time.Millisecond)
	ch <- 2
	<-ch
}
