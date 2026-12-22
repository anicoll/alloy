// ux_region_first_retain: the moved address lies in the first buffer; a
// pointer to an array over it is read after the loop.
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
	var four *[4]byte
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		if i == 0 {
			four = (*[4]byte)(unsafe.Pointer(uintptr(unsafe.Pointer(unsafe.SliceData(a))) + 8))
		}
		total = total*3 + tally(a) - tally(b)
	}
	return total*1000 + tally(four[:])
}

func main() {
	fmt.Println(run([]int{24, 20, 18, 24}))
}
