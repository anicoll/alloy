// ux_bytes_method_safe: the same method on a receiver that is declared in
// the round and read before the round ends.
package main

import (
	"fmt"
	"unsafe"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cursor struct {
	p    *byte
	left int
}

func (c *cursor) aim(b []byte, off uintptr) {
	c.p = (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(unsafe.SliceData(b))) + off))
	c.left = len(b) - int(off)
}

func (c *cursor) peek() int { return int(*c.p) }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		var c cursor
		c.aim(b, 2)
		total = total*3 + tally(b) + c.peek() + c.left
	}
	return total
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
