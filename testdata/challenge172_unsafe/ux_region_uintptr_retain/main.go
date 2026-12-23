// ux_region_uintptr_retain: an address moved into the second buffer of
// round 0 is read after the loop.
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

var kept *byte

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		if i == 0 {
			kept = (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + 6))
		}
		total = total*3 + tally(a) - tally(b)
	}
	return total*1000 + int(*kept)
}

func main() {
	fmt.Println(run([]int{24, 20, 18, 24}))
}
