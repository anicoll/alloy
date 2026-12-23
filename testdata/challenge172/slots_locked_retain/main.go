// slots_locked_retain: a locked getter returns the slot storage itself.
package main

import (
	"fmt"
	"sync"
)

type store struct {
	slots [3][]byte
	mu    sync.Mutex
}

func (c *store) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.mu.Lock()
	c.slots[i] = d
	c.mu.Unlock()
}

func (c *store) Get(i int) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.slots[i]
}

func (c *store) Sum(i int) int {
	t := 0
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t
}

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	held := c.Get(0)
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(held))
	fmt.Println(c.Sum(0))
}
