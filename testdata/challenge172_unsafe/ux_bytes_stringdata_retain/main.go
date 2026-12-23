// ux_bytes_stringdata_retain: StringData of an unsafe.String over the
// buffer is the buffer again, moved by one and kept.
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
		b := make([]byte, n)
		fill(b, byte('a'+i))
		s := unsafe.String(unsafe.SliceData(b), len(b))
		if i == 0 {
			kept = (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(unsafe.StringData(s))) + 1))
		}
		total += len(s) + tally(b)
	}
	return total*1000 + int(*kept)
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
