package main

import "fmt"

type Cache struct{ slots [4][]byte }

func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Cache) Evict(i int) { c.slots[i] = nil }

func main() {
	in1 := make([]byte, 3)
	in1[0] = 1
	in2 := make([]byte, 3)
	in2[0] = 4
	var c Cache
	c.Put(0, in1)
	c.Evict(0)
	c.Put(0, in2)
	fmt.Println(len(c.slots[0]))
}
