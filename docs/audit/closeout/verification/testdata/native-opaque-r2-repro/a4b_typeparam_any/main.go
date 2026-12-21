package main

import (
	"time"

	o "github.com/anicoll/alloy/testdata/native_opaque/helper2"
)

var _ = o.Run
func put2[T any](d *any, v T) { *d = v }

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)

	go func() {
var a any; put(&a, any(1)); put2(&a, done)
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
