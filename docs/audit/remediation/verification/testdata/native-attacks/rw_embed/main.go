package main

import (
	"sync"
	"time"
)

type S struct {
	sync.RWMutex
	d []byte
}

func main() {
	s := &S{}
	data := make([]byte, 64)
	keep := data
	go func() {
		s.RLock()
		_ = keep[0]
		s.RUnlock()
	}()
	time.Sleep(100 * time.Millisecond)
	s.RLock()
	data = nil
	s.RUnlock()
	time.Sleep(10 * time.Millisecond)
}
