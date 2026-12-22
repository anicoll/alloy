// ux_bytes_genericstore_retain: the generic helper itself stores the moved
// address in the variable it is given.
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

func keep[T any](dst **T, b []byte, k uintptr) {
	*dst = (*T)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + k*unsafe.Sizeof(**dst)))
}

func run(sizes []int) int {
	total := 0
	var half *uint16
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			keep(&half, b, 3)
		}
		total += tally(b)
	}
	return total*1000 + int(*half&0xff)
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
