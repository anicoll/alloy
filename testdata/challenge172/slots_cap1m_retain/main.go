// slots_cap1m_retain: as slots_oldreader_retain with a value of exactly 1 MiB.
package main

import "fmt"

type store struct {
	slots [3][]byte
}

func (c *store) Put(i int, in []byte) byte {
	old := c.slots[i]
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
	return first(old)
}

func first(b []byte) byte {
	if len(b) == 0 {
		return 0
	}
	return b[0]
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
	in := make([]byte, 1<<20)
	for j := range in {
		in[j] = 'a'
	}
	c.Put(0, in)
	fmt.Println(c.Put(0, []byte("bbbb")))
	fmt.Println(c.Sum(0))
}
