// Command growth_pointer_integer keeps a pointer into each grown buffer that it
// gets by computing with the address as an integer.
package main

import (
	"fmt"
	"unsafe"
)

func second(b []byte) *byte {
	return (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + 1))
}

func main() {
	var kept []*byte
	for i := range 4 {
		var b []byte
		b = append(b, byte(i), byte('a'+i))
		kept = append(kept, second(b))
	}
	for _, p := range kept {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}
