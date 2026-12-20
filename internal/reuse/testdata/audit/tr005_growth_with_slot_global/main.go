package main

import "fmt"

var lineBytes = []byte("ZZZZZZZZ")

type Cache struct{ slots [4][]byte }

func (c *Cache) Fill(items []string) {
	for i, it := range items {
		j := i % 4
		var lineBytes []byte
		lineBytes = append(lineBytes, it...)
		d := make([]byte, len(lineBytes))
		copy(d, lineBytes)
		c.slots[j] = d
	}
}
func (c *Cache) Sum(i int) int {
	t := len(c.slots[i])
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t
}

func main() {
	var c Cache
	c.Fill([]string{"ab", "cde", "", "xyz", "pqrs"})
	fmt.Println(c.Sum(0), c.Sum(1), c.Sum(2), c.Sum(3))
}
