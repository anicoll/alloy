package main

import "sync"

// The parent joins the child but not the grandchild, which reads after the
// release.

func main() {
	data := make([]byte, 64)
	keep := data
	gate := make(chan struct{})
	fin := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)

	go func() {
		defer wg.Done()
		go func() {
			<-gate
			_ = keep[0]
			close(fin)
		}()
	}()

	wg.Wait()
	data = nil // release; the grandchild is not joined
	close(gate)
	<-fin
}
