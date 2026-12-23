package main

import (
	"fmt"
	"unsafe"
)

var kept []*byte

func second(b []byte) *byte {
	return (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + 1))
}

func main() {
	for i := range 3 {
		b := make([]byte, 100)
		b[1] = byte(i)
		kept = append(kept, second(b))
	}
	for _, p := range kept {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}
