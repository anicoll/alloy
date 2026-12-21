package main

import (
	"time"

	"fx/util"
)

var _ = util.Send

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)

	go func() {
		util.Send(done)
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
