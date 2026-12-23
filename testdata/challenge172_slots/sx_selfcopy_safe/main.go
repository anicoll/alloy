// sx_selfcopy_safe: the new value is a copy of the slot itself and the old one
// is not used again.
package main

import "fmt"

type cell struct {
	v [1][]byte
}

func (c *cell) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.v[i] = d
}

func main() {
	c := &cell{}
	c.Put(0, []byte("stable"))
	for i := 0; i < 3; i++ {
		c.Put(0, c.v[0])
	}
	fmt.Println(string(c.v[0]), len(c.v[0]))
}
