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
		if mu.TryRLock() {
			_ = keep[0]
			mu.RUnlock()
		}
	}()
	time.Sleep(100 * time.Millisecond)
	if mu.TryRLock() {
		data = nil
		mu.RUnlock()
	}
	time.Sleep(10 * time.Millisecond)
}
