package main

import "time"

// A and B each read their own buffer, then signal on one buffered channel.
// main receives ONE token. Under Go's memory model that receive pairs with
// exactly one send (the first); it says nothing about the other goroutine.
// B signals first (A sleeps), so the single receive pairs with B; A's read of
// a is NOT ordered before main's release of a.
func main() {
	a := make([]byte, 64)
	b := make([]byte, 64)
	ka, kb := a, b
	done := make(chan struct{}, 2)
	doneA := make(chan struct{}, 1)
	go func() {
		_ = ka[0]
		time.Sleep(100 * time.Millisecond)
		doneA <- struct{}{}
	}()
	go func() {
		_ = kb[0]
		done <- struct{}{}
	}()
	time.Sleep(300 * time.Millisecond) // both have sent; schedule is benign
	<-done
	a = nil // release a: unordered w.r.t. A's read (only B's send was received)
	b = nil
	time.Sleep(10 * time.Millisecond)
}
