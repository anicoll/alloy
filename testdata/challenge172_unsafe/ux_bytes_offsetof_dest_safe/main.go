// ux_bytes_offsetof_dest_safe: the record written through the computed
// address belongs to the round and dies with it.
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

type record struct {
	id   int
	data []byte
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		var box record
		dst := (*[]byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&box)) + unsafe.Offsetof(box.data)))
		*dst = b[1:]
		total = total*3 + tally(box.data)
	}
	return total
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
