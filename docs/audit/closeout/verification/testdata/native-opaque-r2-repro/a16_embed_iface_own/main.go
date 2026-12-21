package main

import (
	"time"

	o "github.com/anicoll/alloy/testdata/native_opaque/helper2"
)

var _ = o.Run
type S struct{ c chan int }
func (s S) run() { o.SendAny(s.c) }

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)
var s S
s.c = done
	go func() {
o.Run(s.run)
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
