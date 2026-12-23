// ux_region_genericview_retain: a generic view of the second buffer is read
// after the loop.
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

func run(sizes []int) int {
	total := 0
	var kept *uint32
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		if v := view[uint32](b, 8); i == 0 {
			kept = v
		}
		total = total*3 + tally(a) - tally(b)
	}
	return total*1000 + int(*kept&0xff)
}

func main() {
	fmt.Println(run([]int{24, 20, 18, 24}))
}
