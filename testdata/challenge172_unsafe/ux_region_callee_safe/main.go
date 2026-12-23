// ux_region_callee_safe: the helper adds through computed addresses and
// returns a number.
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

func cross(a, b []byte) int {
	t := 0
	for k := uintptr(0); k < uintptr(len(a)); k += 4 {
		t += int(*(*byte)(unsafe.Add(unsafe.Pointer(&a[0]), k))) * int(*(*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + k)))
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
		total += cross(a, b)
		total = total*3 + tally(a) - tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{24, 20, 18, 24}))
}
