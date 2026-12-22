// ux_bytes_generic_map_retain: a generic helper turns the moved address
// into a *uint16 that is a map value read after the loop.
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

func view[T any](b []byte, off uintptr) *T {
	return (*T)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + off))
}

var words = map[int]*uint16{}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		words[i] = view[uint16](b, 4)
		total += tally(b)
	}
	return total*1000 + int(*words[0]&0xff)*2 + int(*words[2]&0xff)
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
