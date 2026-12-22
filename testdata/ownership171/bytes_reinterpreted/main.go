// Command bytes_reinterpreted writes a buffer's address into the buffer and
// reads it back as a number, without converting a pointer to an integer.
package main

import (
	"fmt"
	"unsafe"
)

func self(b []byte) *byte {
	*(*unsafe.Pointer)(unsafe.Pointer(&b[0])) = unsafe.Pointer(&b[16])
	n := *(*uintptr)(unsafe.Pointer(&b[0]))
	return (*byte)(unsafe.Pointer(n))
}

func main() {
	var kept []*byte
	for i := range 4 {
		b := make([]byte, 103-i)
		b[16] = byte('a' + i)
		kept = append(kept, self(b))
	}
	for _, p := range kept {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}
