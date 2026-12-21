package main

import (
	"time"
)

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)

	go func() {
		done <- 1
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		_ = kb[0]
		done <- 2
	}()
	time.Sleep(150 * time.Millisecond)
	<-done // receives the decoy; stamps are in step so the violation is observed
	_ = b[0]
	b = nil
	time.Sleep(10 * time.Millisecond)
}
