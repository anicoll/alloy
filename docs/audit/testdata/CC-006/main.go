package main

import (
	"sync"
	"time"
)

// Reader goroutine reads data under RLock/RUnlock. main later takes RLock
// (not Lock) and releases data. Go gives no happens-before from one
// reader's RUnlock to another reader's RLock, so the read and the release
// are unordered. The shadow runtime orders them (RUnlock releases, RLock acquires).
func main() {
	data := make([]byte, 64)
	keep := data
	var mu sync.RWMutex
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		mu.RLock()
		_ = keep[0]
		mu.RUnlock()
	}()
	time.Sleep(100 * time.Millisecond)
	mu.RLock()
	data = nil
	mu.RUnlock()
	_ = &wg
	time.Sleep(10 * time.Millisecond)
}
