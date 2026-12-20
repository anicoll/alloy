package main

import (
	"sync"
	"time"
)

func main() {
	var mu sync.Mutex
	data := make([]byte, 64)
	keep := data
	go func() {
		mu.Lock()
		_ = keep[0]
		mu.Unlock()
	}()
	time.Sleep(100 * time.Millisecond)
	if mu.TryLock() {
		data = nil
		mu.Unlock()
	}
	time.Sleep(10 * time.Millisecond)
}
