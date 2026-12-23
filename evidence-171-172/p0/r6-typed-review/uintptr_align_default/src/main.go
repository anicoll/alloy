package main

import (
	"fmt"
	"unsafe"
)

var kept []*[16]byte

// aligned returns the first 64-byte aligned block of b.
func aligned(b []byte) *[16]byte {
	return (*[16]byte)(unsafe.Pointer((uintptr(unsafe.Pointer(&b[0])) + 63) &^ 63))
}
func main() {
	for i := range 3 {
		b := make([]byte, 256)
		a := aligned(b)
		a[0] = byte(i)
		kept = append(kept, a)
	}
	for _, p := range kept {
		fmt.Print(p[0], " ")
	}
	fmt.Println()
}
