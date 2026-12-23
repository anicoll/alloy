// ux_region_choice_retain: which buffer is kept depends on the round; round
// 1 keeps the second one.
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
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		p := unsafe.Pointer(&a[0])
		if i&1 == 1 {
			p = unsafe.Pointer(&b[0])
		}
		kept[i] = (*byte)(unsafe.Pointer(uintptr(p) + uintptr(i)))
		total = total*3 + tally(a) - tally(b)
	}
	return total*1000 + int(*kept[1])
}

func main() {
	fmt.Println(run([]int{24, 20, 18, 24}))
}
