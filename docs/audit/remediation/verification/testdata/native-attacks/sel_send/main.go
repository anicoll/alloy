package main

import "time"

func main() {
	a := make([]byte, 64)
	b := make([]byte, 64)
	ka, kb := a, b
	done := make(chan struct{}, 2)
	go func() {
		_ = ka[0]
		select {
		case done <- struct{}{}:
		}
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		_ = kb[0]
		done <- struct{}{}
	}()
	time.Sleep(100 * time.Millisecond)
	<-done // receives A's message (first), B's stamp pairs
	b = nil // b read by B: B's send not received -> real violation
	a = nil
	time.Sleep(10 * time.Millisecond)
}
