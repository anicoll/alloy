package main

import (
	"time"

	opq "github.com/anicoll/alloy/docs/audit/closeout/testdata/NATIVE-OPAQUE-001/helper"
)

var _ = opq.Recv

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)
	go func() {
		_ = kb[0]
		done <- 1 // real message 1, stamp 1
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		done <- 2 // real message 2, stamp 2, unrelated to b
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		opq.Recv(done) // uninstrumented receive takes real message 1
	}()
	time.Sleep(100 * time.Millisecond)
	<-done // really takes message 2, tracker pairs it with stamp 1 (the access to b)
	_ = b[0]
	b = nil
	time.Sleep(10 * time.Millisecond)
}
