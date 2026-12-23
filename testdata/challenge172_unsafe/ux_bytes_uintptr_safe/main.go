// ux_bytes_uintptr_safe: the moved address is read twice and dropped in the
// round.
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
		b := make([]byte, n)
		fill(b, byte('a'+i))
		p := (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + 3))
		*p += 2
		total = total*3 + tally(b) + int(*p)
	}
	return total
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
