package main
import (
"time"
"reflect"
)
var _ = time.Now
type sender interface{ Send(reflect.Value) }
func main() {
	a := make([]byte, 64)
	ka := a
	done := make(chan int, 2)
	go func() {
		var s sender = reflect.ValueOf(done); s.Send(reflect.ValueOf(1))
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
