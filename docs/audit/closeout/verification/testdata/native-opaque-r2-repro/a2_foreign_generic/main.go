package main

import (
	"time"
"sync/atomic"
	o "github.com/anicoll/alloy/testdata/native_opaque/helper2"
)

var _ = o.Run

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)
var ap atomic.Pointer[chan int]
	go func() {
ap.Store(&done); o.SendAny(*ap.Load())
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		_ = kb[0]
		done <- 2
	}()
	time.Sleep(150 * time.Millisecond)
	<-done
	_ = b[0]
	b = nil
	time.Sleep(10 * time.Millisecond)
}
