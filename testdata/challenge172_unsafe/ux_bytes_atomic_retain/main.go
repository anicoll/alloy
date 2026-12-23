// ux_bytes_atomic_retain: the moved address is published with
// atomic.StorePointer and loaded after the loop.
package main

import (
	"fmt"
	"sync/atomic"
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

var slot unsafe.Pointer

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			atomic.StorePointer(&slot, unsafe.Pointer(uintptr(unsafe.Pointer(&b[0]))+7))
		}
		total += tally(b)
	}
	return total*1000 + int(*(*byte)(atomic.LoadPointer(&slot)))
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
