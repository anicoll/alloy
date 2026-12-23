// slots_generations_safe: one slot is replaced many times with shorter, longer
// and empty values, and read only between replacements.
package main

import "fmt"

type store struct {
	slots [3][]byte
}

func (c *store) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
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
	for _, s := range []string{"generation one", "two", "three!", "", "a longer generation five", "six"} {
		c.Put(1, []byte(s))
		fmt.Println(len(c.slots[1]), c.Sum(1))
	}
}
