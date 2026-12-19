package main

import "fmt"

type Cache struct{ slots [4][]byte }

func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

// Replace reads the old value, replaces it, then still uses the old one:
// the old value survives the store, so it must not be retired.
func (c *Cache) Replace(i int, in []byte) int {
	old := c.slots[i]
	c.Put(i, in)
	n := 0
	for _, b := range old {
		n += int(b)
	}
	return n
}

func main() {
	in1 := make([]byte, 3)
	in1[0] = 1
	in2 := make([]byte, 3)
	in2[0] = 9
	var c Cache
	c.Put(0, in1)
	fmt.Println(c.Replace(0, in2))
}
