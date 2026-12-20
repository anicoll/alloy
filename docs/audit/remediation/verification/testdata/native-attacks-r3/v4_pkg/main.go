package main
import (
"time"
"fx/rh"
)
var _ = time.Now
func main() {
	a := make([]byte, 64)
	ka := a
	done := make(chan int, 2)
	go func() {
		rh.Send(done)
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		_ = ka[0]
		done <- 1
	}()
	time.Sleep(50 * time.Millisecond)
	<-done
	a = nil
	time.Sleep(10 * time.Millisecond)
}
