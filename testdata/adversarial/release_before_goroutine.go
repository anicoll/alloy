package main

import "sync"

// Fixture 3: Release before goroutine completion
// The buffer is released before the goroutine finishes accessing it.

var buf []byte

func main() {
	buf = make([]byte, 128)
	
	var wg sync.WaitGroup
	wg.Add(1)
	
	go func() {
		defer wg.Done()
		// This access happens after the main function releases the buffer
		if len(buf) > 0 {
			_ = buf[0]
		}
	}()
	
	// Release happens before goroutine completes
	buf = nil
	
	// Don't wait for the goroutine to finish
}
