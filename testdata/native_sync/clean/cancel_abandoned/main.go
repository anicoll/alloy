package main

import "sync"

// Cancelled work: the worker never touches the buffer once cancelled, so
// abandoning it is safe.

func main() {
	data := make([]byte, 64)
	cancel := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)

	go func() {
		defer wg.Done()
		<-cancel
	}()

	_ = data[0]
	close(cancel)
	wg.Wait()
}
