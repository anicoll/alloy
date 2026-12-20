package main

import "time"

func use(int) {}

// G1 sends msg1 (after reading a); an uninstrumented-form receive (<-done as call arg)
// consumes it in goroutine R. G2 sends msg2 (after reading b). main's plain receive
// gets msg2 -> pairs (wrongly) with G1's stamp. main then releases a: G1's read of a
// IS ordered (G1 send -> R recv, but R's recv does not order to main) -> real violation of a.
func main() {
	a := make([]byte, 64)
	b := make([]byte, 64)
	ka, kb := a, b
	done := make(chan int, 2)
	go func() {
		_ = ka[0]
		done <- 1
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		use(<-done)
	}()
	time.Sleep(50 * time.Millisecond)
	go func() {
		_ = kb[0]
		done <- 2
	}()
	time.Sleep(50 * time.Millisecond)
	<-done // gets msg2 (from G2)
	a = nil // G1's read is NOT ordered before this
	b = nil
	time.Sleep(10 * time.Millisecond)
}
