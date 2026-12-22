// Command regions_pointer_integer keeps pointers into the buffers of a cohort
// that it gets by computing with their addresses as integers.
package main

import (
	"fmt"
	"unsafe"
)

type reader struct{ cur *byte }

func (r *reader) at(b []byte, off uintptr) {
	r.cur = (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + off))
}

func main() {
	kept := make([]reader, 8)
	for i := range 4 {
		b := make([]byte, 103-i)
		c := make([]byte, 103-i)
		b[3], c[2] = byte('a'+i), byte('A'+i)
		kept[2*i].at(b, 3)
		kept[2*i+1].at(c, 2)
	}
	for _, r := range kept {
		fmt.Print(*r.cur, " ")
	}
	fmt.Println()
}
