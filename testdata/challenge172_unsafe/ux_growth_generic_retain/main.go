// ux_growth_generic_retain: a generic cursor keeps the moved address
// between rounds.
package main

import (
	"fmt"
	"unsafe"
)

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cursor[T any] struct{ p *T }

func (c *cursor[T]) at(p *T, k int) {
	c.p = (*T)(unsafe.Pointer(uintptr(unsafe.Pointer(p)) + uintptr(k)*unsafe.Sizeof(*p)))
}

func run(rows []string) int {
	total := 0
	var c cursor[byte]
	for i, row := range rows {
		var buf []byte
		for k := 0; k < len(row); k += 8 {
			buf = append(buf, row[k:min(k+8, len(row))]...)
		}
		if i == 0 {
			c.at(&buf[0], 11)
		}
		total = total*3 + tally(buf)
	}
	return total*1000 + int(*c.p)
}

func main() {
	fmt.Println(run([]string{"first line of forty characters, padded..", "next line of forty characters, padded...", "third one of forty characters, padded...", "last"}))
}
