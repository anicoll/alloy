package main

import "sync"

// The child takes a reference inside the critical section and keeps using it
// after Unlock. The parent's release inside its own critical section is
// ordered after the child's, but not after the retained use.

func main() {
	data := make([]byte, 64)
	keep := data
	var mu sync.Mutex
	unlocked := make(chan struct{})
	gate := make(chan struct{})
	fin := make(chan struct{})

	go func() {
		mu.Lock()
		ref := keep
		mu.Unlock()
		close(unlocked)
		<-gate
		_ = ref[0]
		close(fin)
	}()

	<-unlocked
	mu.Lock()
	data = nil
	mu.Unlock()
	close(gate)
	<-fin
}
