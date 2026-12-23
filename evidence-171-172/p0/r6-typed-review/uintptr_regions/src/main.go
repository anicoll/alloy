package main

import (
	"fmt"
	"unsafe"
)

var kept []*byte
var total int

func second(b []byte) *byte { return (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + 1)) }
func sum(a, b []byte) int   { return int(a[0]) + int(b[0]) }
func main() {
	for i := range 3 {
		a := make([]byte, 100)
		b := make([]byte, 200)
		a[0], b[0], b[1] = 1, 2, byte(i)
		total += sum(a, b)
		kept = append(kept, second(b))
	}
	for _, p := range kept {
		fmt.Print(*p, " ")
	}
	fmt.Println(total)
}
