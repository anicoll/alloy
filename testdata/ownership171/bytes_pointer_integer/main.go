// Command bytes_pointer_integer keeps a pointer into each buffer that it gets by
// computing with the address as an integer.
package main

import (
	"fmt"
	"unsafe"
)

func second(b []byte) *byte {
	return (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + 1))
}

func at(p, off uintptr) *byte { return (*byte)(unsafe.Pointer(p + off)) }

func third(b []byte) *byte { return at(uintptr(unsafe.Pointer(&b[0])), 2) }

func main() {
	var kept []*byte
	for i := range 4 {
		b := make([]byte, 103-i)
		b[1] = byte('a' + i)
		kept = append(kept, second(b))
	}
	for i := range 4 {
		b := make([]byte, 103-i)
		b[2] = byte('a' + i)
		kept = append(kept, third(b))
	}
	for _, p := range kept {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}
