package main

import (
	"encoding/json"
	"fmt"
)

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) sum(i int) int {
	t := 0
	for _, b := range c.slots[i] {
		t = t*31 + int(b)
	}
	return t
}

var a, b = []byte("aaaa"), []byte("bbbb")

func str(p []byte) string { return string(p) }

var c cache

type T struct{}

func (T) MarshalJSON() ([]byte, error) { c.put(0, b); return []byte("1"), nil }

type W struct{ X []T }

func main() { c.put(0, a); o := c.slots[0]; json.Marshal(&W{[]T{{}}}); fmt.Println(string(o)) }
