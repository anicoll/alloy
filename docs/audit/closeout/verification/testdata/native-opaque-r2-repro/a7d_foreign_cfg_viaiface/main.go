package main

import (
	"time"
opq "github.com/anicoll/alloy/testdata/native_opaque/helper"
	o "github.com/anicoll/alloy/testdata/native_opaque/helper2"
)

var _ = o.Run

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)
var x any = opq.Config{}
var y opq.Config = x.(opq.Config)
y.Out = done
x = y
	go func() {
opq.Run(x.(opq.Config))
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
