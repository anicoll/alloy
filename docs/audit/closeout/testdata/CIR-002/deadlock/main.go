package main

import (
	"sync"
	"time"
)

func use(b []byte) int { return int(b[0]) }

func main() {
	b := make([]byte, 8)
	b[0] = 1
	println(use(b))
	var mu sync.Mutex
	mu.Lock()
	go func() { time.Sleep(time.Hour) }() // a pending timer stops the runtime reporting "all goroutines asleep"
	mu.Lock()
}
