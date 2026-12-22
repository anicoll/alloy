// sx_basic_safe: every read ends before the next put to the same slot.
package main

import "fmt"

type cache struct {
	slots [2][]byte
}

func (c *cache) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func main() {
	c := &cache{}
	for i := 0; i < 6; i++ {
		c.Put(i%2, []byte{byte('a' + i), byte('A' + i)})
		fmt.Println(string(c.slots[i%2]))
	}
}
