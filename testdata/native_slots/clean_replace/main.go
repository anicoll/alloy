package main

import "fmt"

type Cache struct{ slots [4][]byte }

func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Cache) Sum(i int) int {
	t := 0
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t
}

// Replacing fresh copies in two slots, with read-only readers: the analysis
// finds every store eligible, so each replaced value is retired and no
// access ever follows a retirement.
func main() {
	var c Cache
	payload := make([]byte, 4)
	total := 0
	for r := 0; r < 6; r++ {
		payload[0] = byte(r)
		c.Put(r%2, payload)
		total += c.Sum(r % 2)
	}
	fmt.Println(total)
}
