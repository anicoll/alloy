package main
import (
"time"
. "reflect"
)
var _ = time.Now
func main() {
	a := make([]byte, 64)
	ka := a
	done := make(chan int, 2)
	go func() {
		Select([]SelectCase{{Dir: SelectSend, Chan: ValueOf(done), Send: ValueOf(1)}})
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
