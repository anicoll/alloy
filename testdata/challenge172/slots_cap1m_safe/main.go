// slots_cap1m_safe: as slots_generations_safe with values just below, at and above
// 1 MiB.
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
	for i, n := range []int{1 << 20, 5, 1<<20 + 1, 9, 1<<20 - 1, 1 << 20, 0, 3} {
		in := make([]byte, n)
		for j := range in {
			in[j] = byte('a' + i)
		}
		c.Put(1, in)
		fmt.Println(len(c.slots[1]), c.Sum(1))
	}
}
