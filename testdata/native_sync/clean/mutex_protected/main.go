package main

import "sync"

// Positive control: every access happens inside the mutex-protected region
// and the parent releases only after joining the reader.

func main() {
	data := make([]byte, 64)
	var mu sync.Mutex
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		mu.Lock()
		_ = data[0]
		mu.Unlock()
	}()

	wg.Wait()
	mu.Lock()
	data = nil
	mu.Unlock()
}
