// sx_embedded_safe: the container is embedded in a struct that is only used
// through a pointer.
package main

import "fmt"

type buffers struct {
	b [2][]byte
}

func (x *buffers) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	x.b[i] = d
}

type client struct {
	name string
	buffers
}

func main() {
	c := &client{name: "c1"}
	for _, s := range []string{"hello", "hullo", "bye"} {
		c.Put(1, []byte(s))
		fmt.Println(c.name, c.b[1][0], len(c.b[1]))
	}
}
