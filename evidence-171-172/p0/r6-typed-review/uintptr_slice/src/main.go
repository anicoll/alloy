package main

import (
	"fmt"
	"unsafe"
)

type el struct {
	n int
	p *int
}

var kept []*int

func second(b []el) *int {
	return (*int)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + unsafe.Sizeof(b[0])))
}
func main() {
	for i := range 3 {
		b := make([]el, 10+i)
		b[1].n = i
		kept = append(kept, second(b))
	}
	for _, p := range kept {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}
