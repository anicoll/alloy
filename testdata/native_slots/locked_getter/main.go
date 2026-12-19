package main

import (
	"fmt"
	"sync"
)

type Cache struct {
	mu    sync.RWMutex
	slots [4][]byte
}

func (c *Cache) Put(i int, in []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

// The lock protects fetching the header, not the caller's later reads.
func (c *Cache) Get(i int) []byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.slots[i]
}

func main() {
	in1 := make([]byte, 3)
	in1[0] = 1
	in2 := make([]byte, 3)
	in2[0] = 4
	var c Cache
	c.Put(0, in1)
	held := c.Get(0)
	c.Put(0, in2)
	fmt.Println(held[0])
}
