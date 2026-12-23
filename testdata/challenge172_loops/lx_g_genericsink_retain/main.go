// lx_g_genericsink_retain: the slice instantiation of a generic setter stores
// the buffer.
package main

import "fmt"

type cell[T any] struct{ v T }

func set[T any](c *cell[T], v T) { c.v = v }

func main() {
	var cells [3]cell[[]byte]
	var sizes [3]cell[int]
	for i, w := range []string{"abc", "de", "f"} {
		var buf []byte
		buf = append(buf, w...)
		set(&sizes[i], len(buf))
		set(&cells[i], buf)
	}
	for i := range cells {
		fmt.Println(sizes[i].v, string(cells[i].v))
	}
}
