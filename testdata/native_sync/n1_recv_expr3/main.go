package main

import "time"

func use(int) {}

func main() {
	a := make([]byte, 64)
	ka := a
	done := make(chan int, 2)
	go func() {
		_ = ka[0]
		done <- 1
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		use(<-done) // consumes msg1 (G1's); not instrumented as a receive
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		done <- 2
	}()
	time.Sleep(50 * time.Millisecond)
	<-done  // gets msg2; no order with G1's read of a
	a = nil // real unsynchronized release w.r.t. G1's read
	time.Sleep(10 * time.Millisecond)
}
