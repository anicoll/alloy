package main

import (
	"fx/util"
	"time"
)

func main() {
	a := make([]byte, 64)
	b := make([]byte, 64)
	ka, kb := a, b
	done := make(chan struct{}, 2)
	go func() {
		_ = ka[0]
		util.Send(done)
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		_ = kb[0]
		done <- struct{}{}
	}()
	time.Sleep(100 * time.Millisecond)
	<-done
	b = nil
	a = nil
	time.Sleep(10 * time.Millisecond)
}
