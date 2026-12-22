// gx_slots_view_safe: a generic reader that copies for every type argument.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type cache struct{ slots [4][]byte }

func (c *cache) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

// view returns T(slot): a copy for a string, the slot array for a byte slice.
func view[T text](c *cache, i int) T { return T(c.slots[i]) }

type name string

func main() {
	c := &cache{}
	c.Put(0, []byte("first value"))
	text := view[string](c, 0)
	f := view[name]
	old := f(c, 0)
	c.Put(0, []byte("second"))
	fmt.Println(text, old, view[string](c, 0))
}
