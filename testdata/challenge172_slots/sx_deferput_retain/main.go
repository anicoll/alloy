// sx_deferput_retain: the result is set to the old header before the deferred
// put runs, so the caller reads the old value after the replacement.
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

func (c *cache) Take(i int, next string) []byte {
	defer c.Put(i, []byte(next))
	return c.slots[i]
}

func main() {
	c := &cache{}
	c.Put(0, []byte("first"))
	a := c.Take(0, "again")
	b := c.Take(0, "third")
	fmt.Println(string(a), string(b), string(c.slots[0]))
}
