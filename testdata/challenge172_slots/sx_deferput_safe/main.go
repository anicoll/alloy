// sx_deferput_safe: the result is converted to a string before the deferred
// put runs.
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

func (c *cache) Take(i int, next string) string {
	defer c.Put(i, []byte(next))
	return string(c.slots[i])
}

func main() {
	c := &cache{}
	c.Put(0, []byte("first"))
	a := c.Take(0, "again")
	b := c.Take(0, "third")
	fmt.Println(a, b, string(c.slots[0]))
}
