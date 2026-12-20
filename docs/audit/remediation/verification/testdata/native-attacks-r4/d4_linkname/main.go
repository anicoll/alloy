package main

import (
	"time"
	_ "unsafe"
)

type T struct{ n int }

//go:linkname chanrecv reflect.chanrecv
func chanrecv(ch *int, nb bool, val *int) (selected, received bool)

func main() {
	a := &T{1}
	done := make(chan int, 1)
	go func() { _ = a.n; done <- 1 }()
	var v int
	chanrecv((*int)(*(*unsafePtr)(nil)), false, &v)
	a = nil
	time.Sleep(10 * time.Millisecond)
}
type unsafePtr = *int
