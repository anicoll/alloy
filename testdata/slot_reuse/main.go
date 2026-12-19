package main

import "fmt"

type Cache struct{ slots [4][]byte }

// Put stores a fresh copy: eligible, because nothing reads a slot except
// Sum, which only reads.
func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Cache) Sum(i int) int {
	t := len(c.slots[i])
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t
}

type Shared struct{ slots [4][]byte }

// PutShared is rejected: Get hands slot content to callers.
func (c *Shared) PutShared(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Shared) Get(i int) []byte { return c.slots[i] }

func main() {
	var c Cache
	var s Shared
	total := 0
	for r := 0; r < 20; r++ {
		in := make([]byte, r%6)
		for k := range in {
			in[k] = byte(r + k)
		}
		c.Put(r%4, in)
		s.PutShared(r%4, in)
		total += c.Sum(r%4) + len(s.Get(r%4))
	}
	fmt.Println(total)
}
