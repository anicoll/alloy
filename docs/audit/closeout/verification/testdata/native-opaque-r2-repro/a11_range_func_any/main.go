package main

import (
	"time"

	o "github.com/anicoll/alloy/testdata/native_opaque/helper2"
)

var _ = o.Run
func seq(c chan int) func(func(chan int) bool) { return func(y func(chan int) bool) { y(c) } }

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)

	go func() {
var a any; for a = range seq(done) { }; o.SendAny(a)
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
