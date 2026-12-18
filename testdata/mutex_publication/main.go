package main

import (
	"fmt"
	"sync"
)

type holder struct {
	mu sync.Mutex
	b  []byte
}

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

// Excluded in v1: publication through mutex-guarded shared state is
// dynamic sharing. Mutual exclusion does not stop a reader retaining
// h.b after unlocking, and the holder outlives this function.
func launch(out chan<- byte) {
	h := &holder{}
	h.mu.Lock()
	h.b = build(4)
	h.mu.Unlock()
	h.mu.Lock()
	b := h.b
	h.mu.Unlock()
	go consume(b, out)
}

func consume(p []byte, out chan<- byte) {
	v := p[0]
	out <- v
}

func main() {
	out := make(chan byte)
	launch(out)
	fmt.Println(<-out)
}
