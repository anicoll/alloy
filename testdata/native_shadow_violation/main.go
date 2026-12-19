package main

import (
	"sync"
	"time"
)

func main() {
	var wg sync.WaitGroup
	wg.Add(1)
	
	// Allocate a buffer
	buf := make([]byte, 128)
	
	go func() {
		defer wg.Done()
		time.Sleep(10 * time.Millisecond)
		// This access happens after the main function has returned
		_ = buf[0]
	}()
	
	// Release the buffer (logically)
	wg.Wait()
}