package main

import "time"

func main() {
	a := make([]byte, 64)
	ka := a
	ch := make(chan int)
	go func() {
		_ = ka[0]
		close(ch)
	}()
	for range ch {
	}
	a = nil
	time.Sleep(10 * time.Millisecond)
}
