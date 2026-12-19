package main

import "sync"

// Fixture 4: Early WaitGroup completion
// The WaitGroup is marked as done before the goroutine finishes accessing the buffer.

var buf []byte

func main() {
	buf = make([]byte, 128)
	
	var wg sync.WaitGroup
	wg.Add(1)
	
	go func() {
		// Signal completion before accessing the buffer
		wg.Done()
		
		// But then access the buffer after signaling
		if len(buf) > 0 {
			_ = buf[0]
		}
	}()
	
	wg.Wait()
	
	// Access after WaitGroup completion (but goroutine may still be running)
	if len(buf) > 0 {
		_ = buf[0]
	}
}
