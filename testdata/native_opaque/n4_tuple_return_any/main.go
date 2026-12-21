package main

import (
	"time"

	o "github.com/anicoll/alloy/testdata/native_opaque/helper2"
)

var _ = o.Run

func two(c chan int) (chan int, int) { return c, 1 }
func ret(c chan int) (any, int)      { return two(c) }

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)
	a, _ := ret(done)
	go func() {
		o.SendAny(a)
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
