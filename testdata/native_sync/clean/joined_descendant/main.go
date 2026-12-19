package main

import "sync"

// Positive control: the child's own descendant is joined before the child
// reports completion, so the parent's release follows every access.

func main() {
	data := make([]byte, 64)
	keep := data
	var outer, inner sync.WaitGroup

	outer.Add(1)
	go func() {
		defer outer.Done()
		inner.Add(1)
		go func() {
			defer inner.Done()
			_ = keep[0]
		}()
		inner.Wait()
	}()

	outer.Wait()
	data = nil
}
