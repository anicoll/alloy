package main

import "time"

// Correct program whose channels never leave the analysed package: they are
// passed to a top-level function and a concrete-receiver method of this
// package, stored in local variables, compared with nil and returned. The
// containment rule must NOT make it incomplete.

type worker struct{ id int }

func (w *worker) signal(done chan<- int) { done <- w.id }

func produce(out chan<- int) { out <- 1 }

func newDone() chan int { return make(chan int, 1) }

func main() {
	b := make([]byte, 64)
	done := newDone()
	fin := make(chan int, 1)
	var w worker
	w.id = 1
	if done == nil {
		return
	}
	go func() {
		_ = b[0]
		w.signal(done)
		produce(fin)
	}()
	<-done
	<-fin
	_ = b[0]
	b = nil
	time.Sleep(10 * time.Millisecond)
}
