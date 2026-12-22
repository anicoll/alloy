// gx_slots_ifaceget_safe: the reader is called only through an interface and returns a copy.
package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) Text(i int) string { return string(c.slots[i]) }

type texter interface{ Text(i int) string }

func main() {
	c := &cache{}
	var t texter = c
	c.Put(0, []byte("first value"))
	old := t.Text(0)
	c.Put(0, []byte("second"))
	fmt.Println(old, t.Text(0))
}
