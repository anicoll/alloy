package main

import (
	_ "reflect"
	"time"
)

type T struct{ n int }

func main() {
	a := &T{1}
	done := make(chan int, 1)
	go func() { _ = a.n; done <- 1 }()
	<-done
	a = nil
	time.Sleep(10 * time.Millisecond)
}
