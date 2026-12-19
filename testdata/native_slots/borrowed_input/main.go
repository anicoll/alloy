package main

import "fmt"

type Cache struct{ slots [4][]byte }

// PutBorrowed stores the caller's slice itself: the cache does not own it.
func (c *Cache) PutBorrowed(i int, in []byte) { c.slots[i] = in }

// The caller keeps using its slice after the cache moved on to another
// value. Retiring the replaced entry would retire the caller's data.
func main() {
	var c Cache
	mine := make([]byte, 8)
	mine[0] = 7
	other := make([]byte, 8)
	c.PutBorrowed(0, mine)
	c.PutBorrowed(0, other)
	fmt.Println(mine[0] + other[0])
}
