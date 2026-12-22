// sx_doublestore_retain: one allocation is stored in two slots; the next put
// to the first one must not touch the second.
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

func (c *cache) Both(i, j int, v []byte) {
	c.Put(i, v)
	c.slots[j] = c.slots[i]
}

func main() {
	c := &cache{}
	c.Both(0, 1, []byte("shared"))
	c.Put(0, []byte("single"))
	fmt.Println(string(c.slots[0]), string(c.slots[1]))
}
