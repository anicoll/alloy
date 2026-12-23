// ux_bytes_align_retain: rounding an address up with &^ stays inside the
// buffer; the word there is read after the loop.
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

var word *uint64

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			word = (*uint64)(unsafe.Pointer((uintptr(unsafe.Pointer(&b[1])) + 7) &^ 7))
		}
		total += tally(b)
	}
	return total*1000 + int(*word&0xff)
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
