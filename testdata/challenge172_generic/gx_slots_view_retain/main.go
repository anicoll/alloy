// gx_slots_view_retain: a generic reader shares the slot for one type argument only.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

type cacheView struct{ slots [4][]byte }

func (c *cacheView) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

// view returns T(slot): a copy for a string, the slot array for a byte slice.
func view[T text](c *cacheView, i int) T { return T(c.slots[i]) }

func main() {
	c := &cacheView{}
	c.Put(0, []byte("first value"))
	text := view[string](c, 0)
	f := view[raw]
	old := f(c, 0)
	c.Put(0, []byte("second"))
	fmt.Println(text, string(old), view[string](c, 0))
}
