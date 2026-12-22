// ux_bytes_twostep_retain: one helper returns the moved address as
// unsafe.Pointer and a second one converts it to an array pointer.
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

func raw(b []byte, off uintptr) unsafe.Pointer {
	return unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + off)
}

func three(p unsafe.Pointer) *[3]byte { return (*[3]byte)(p) }

var kept *[3]byte

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if kept == nil {
			kept = three(raw(b, 10))
		}
		total += tally(b)
	}
	return total*1000 + tally(kept[:])
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
