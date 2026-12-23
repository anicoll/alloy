// ux_bytes_calleeadd_field_retain: a helper does the arithmetic and returns
// the address, which a field of a longer-lived record keeps.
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

type holder struct {
	at *byte
}

func shift(p unsafe.Pointer, off uintptr) *byte {
	return (*byte)(unsafe.Pointer(uintptr(p) + off))
}

func run(sizes []int) int {
	total := 0
	h := &holder{}
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if h.at == nil {
			h.at = shift(unsafe.Pointer(&b[0]), 5)
		}
		total += tally(b)
	}
	return total*1000 + int(*h.at)
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
