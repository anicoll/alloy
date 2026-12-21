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
	reqs := make(chan chan int, 1)
	go func() { opq.Serve(reqs) }()
	reqs <- done
	go func() {
		time.Sleep(time.Millisecond)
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
