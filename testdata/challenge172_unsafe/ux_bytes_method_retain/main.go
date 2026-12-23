// ux_bytes_method_retain: the method stores the moved address in its
// receiver, which outlives the round.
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
	var c cursor
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 1 {
			c.aim(b, 2)
		}
		total += tally(b)
	}
	return total*1000 + c.peek() + c.left
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
