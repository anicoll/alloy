// ux_bytes_closure_retain: a function value holds the moved address and is
// called after the loop.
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
	var read func() byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		p := (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + 1))
		if i == 0 {
			read = func() byte { return *p }
		}
		total += tally(b) + int(*p)
	}
	return total*1000 + int(read())
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
