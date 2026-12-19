package main

import "sync"

// WaitGroup joined borrowing: the parent releases only after Wait.

func main() {
	data := make([]byte, 64)
	var wg sync.WaitGroup
	wg.Add(1)

	go func() {
		defer wg.Done()
		_ = data[0]
	}()

	wg.Wait()
	_ = data[0]
}
