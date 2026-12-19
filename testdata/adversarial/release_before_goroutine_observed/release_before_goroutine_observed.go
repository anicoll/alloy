package main

import "sync"

// Release before goroutine completion, made observable: the goroutine holds
// its own reference and waits for a gate, so its read deterministically
// happens after the premature release.

func main() {
	buf := make([]byte, 128)
	b := buf

	gate := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-gate
		_ = b[0]
	}()

	buf = nil // premature release; the goroutine still needs the storage
	close(gate)
	wg.Wait()
}
