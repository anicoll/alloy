// ux_region_uintptr_safe: addresses in both buffers are used to swap one
// byte and then dropped.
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

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		p := (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&a[0])) + 2))
		q := (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + 2))
		*p, *q = *q, *p
		total = total*3 + tally(a) - tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{24, 20, 18, 24}))
}
