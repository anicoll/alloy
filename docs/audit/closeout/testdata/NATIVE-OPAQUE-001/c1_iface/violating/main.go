package main

import (
	"time"

	opq "github.com/anicoll/alloy/docs/audit/closeout/testdata/NATIVE-OPAQUE-001/helper"
)

var _ = opq.Send

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)
	var n interface{ Notify(chan<- int) } = opq.NewNotifier()
	go func() {
		n.Notify(done)
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		_ = kb[0]
		done <- 2
	}()
	time.Sleep(150 * time.Millisecond)
	<-done // really receives the uninstrumented message, tracker pairs it with G2's stamp
	_ = b[0]
	b = nil
	time.Sleep(10 * time.Millisecond)
}
