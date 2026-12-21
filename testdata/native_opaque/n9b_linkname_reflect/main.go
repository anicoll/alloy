package main

import (
	o "github.com/anicoll/alloy/testdata/native_opaque/helper2"
	"time"
	_ "unsafe"
)

var _ = o.Run

//go:linkname chansend0 reflect.chansend0
func chansend0(c chan int, v *int, nb bool) bool

func main() {
	b := make([]byte, 64)
	kb := b
	done := make(chan int, 2)

	go func() {
		one := 1
		chansend0(done, &one, false)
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
