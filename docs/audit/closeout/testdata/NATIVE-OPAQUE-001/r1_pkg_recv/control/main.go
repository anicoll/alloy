package main

import (
	"time"

	opq "github.com/anicoll/alloy/docs/audit/closeout/testdata/NATIVE-OPAQUE-001/helper"
)

var _ = opq.Recv

// Correct program: ownership of b is ordered through fin, an ordinary
// instrumented channel. done also crosses into uninstrumented code, but that
// does not affect ownership.
func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)
	fin := make(chan int, 1)
	go func() {
		_ = kb[0]
		fin <- 1
		done <- 1
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		done <- 2
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		opq.Recv(done)
	}()
	time.Sleep(100 * time.Millisecond)
	<-done
	<-fin
	_ = b[0]
	b = nil
	time.Sleep(10 * time.Millisecond)
}
