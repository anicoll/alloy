package main

import (
	"sync"
	"time"
)

type S struct {
	mu sync.RWMutex
}

func main() {
	s := &S{}
	data := make([]byte, 64)
	keep := data
	go func() {
		s.mu.RLock()
		_ = keep[0]
		s.mu.RUnlock()
	}()
	time.Sleep(100 * time.Millisecond)
	s.mu.RLock()
	data = nil
	s.mu.RUnlock()
	time.Sleep(10 * time.Millisecond)
}
