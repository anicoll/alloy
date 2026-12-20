package main

import "sync/atomic"

// Atomic publication: the child's read happens before its atomic Store,
// main's atomic Load observes the Store, so the read happens before the
// release (Go memory model: atomics are sequentially consistent and synchronize).
func main() {
	data := make([]byte, 64)
	keep := data
	var flag atomic.Bool
	go func() {
		_ = keep[0]
		flag.Store(true)
	}()
	for !flag.Load() {
	}
	data = nil
}
