// ux_bytes_backward_retain: an address near the end is moved back in a
// second step; the window made there is read after the loop.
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

var window []byte

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		p := unsafe.Pointer(&b[n-1])
		p = unsafe.Pointer(uintptr(p) - 9)
		if i == 0 {
			window = unsafe.Slice((*byte)(p), 4)
		}
		total += tally(b)
	}
	return total*1000 + tally(window)
}

func main() {
	fmt.Println(run([]int{40, 40, 40, 40}))
}
