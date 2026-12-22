// ux_bytes_branchmove_retain: the address is moved on one path only;
// whichever address results is kept.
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

var kept [4]*byte

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		p := unsafe.Pointer(&b[0])
		if n%2 == 0 {
			p = unsafe.Pointer(uintptr(p) + uintptr(n)/2)
		}
		for k := 0; k < 3; k++ {
			p = unsafe.Pointer(uintptr(p) + 1)
		}
		kept[i] = (*byte)(p)
		total += tally(b)
	}
	for _, p := range kept {
		total = total*5 + int(*p)
	}
	return total
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
