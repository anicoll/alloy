package main

import "time"

func main() {
	a := make([]byte, 64)
	ka := a
	var x any = make(chan int)
	go func() {
		_ = ka[0]
		x.(chan int) <- 1
	}()
	<-x.(chan int)
	a = nil
	time.Sleep(10 * time.Millisecond)
}
