package main

import (
	"encoding/gob"
	"io"
	"time"
)

type T struct{ n int }
type W struct{ C chan int }

func main() {
	a := &T{1}
	done := make(chan int, 1)
	go func() { _ = a.n; done <- 1 }()
	gob.NewEncoder(io.Discard).Encode(W{C: done})
	<-done
	a = nil
	time.Sleep(10 * time.Millisecond)
}
