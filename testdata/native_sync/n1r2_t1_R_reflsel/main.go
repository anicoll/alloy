package main

import (
	"reflect"
	"time"
)

var _ = reflect.ValueOf
var _ = time.Now

func use(int) {}
func recvOf(c chan int) int { return <-c }


type Q struct{ c chan int }
func (q *Q) get() int { return <-q.c }
func sendTo(c chan int, v int) { c <- v }
func return2() {}

func main() {
	a := make([]byte, 64)
	ka := a
	done := make(chan int, 2)
	go func() {
		_ = ka[0]
		done <- 1
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		reflect.Select([]reflect.SelectCase{{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(done)}})
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		done <- 2
	}()
	time.Sleep(50 * time.Millisecond)
	<-done
	a = nil
	time.Sleep(10 * time.Millisecond)
}
