// ux_bytes_generic_safe: the generic view is read and dropped inside the
// round.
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

func view[T any](b []byte, off uintptr) *T {
	return (*T)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + off))
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total = total*3 + int(*view[uint16](b, 4)&0xff) + int(*view[uint8](b, 1))
	}
	return total
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
