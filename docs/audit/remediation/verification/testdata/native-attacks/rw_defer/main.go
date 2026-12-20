package main

import (
	"sync"
	"time"
)

func main() {
	var mu sync.RWMutex
	data := make([]byte, 64)
	keep := data
	go func() {
		mu.RLock()
		defer mu.RUnlock()
		_ = keep[0]
	}()
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	data = nil
	mu.Unlock()
	time.Sleep(10 * time.Millisecond)
}
