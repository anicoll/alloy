package main

import (
	"time"
	"unsafe"
)

type T struct{ n int }

type fake struct{ c chan int }

func main() {
	a := &T{1}
	done := make(chan int, 1)
	go func() { _ = a.n; done <- 1 }()
	p := (*fake)(unsafe.Pointer(&struct{ c chan int }{done}))
	<-p.c
	a = nil
	time.Sleep(10 * time.Millisecond)
}
