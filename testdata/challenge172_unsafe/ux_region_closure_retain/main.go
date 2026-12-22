// ux_region_closure_retain: a function value reads through an address in
// the second buffer after the loop.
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
	var read func() int
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		p := unsafe.Pointer(&b[0])
		p = unsafe.Pointer(uintptr(p) + 1)
		if i == 0 {
			read = func() int { return int(*(*byte)(p)) }
		}
		total = total*3 + tally(a) - tally(b)
	}
	return total*1000 + read()
}

func main() {
	fmt.Println(run([]int{24, 20, 18, 24}))
}
