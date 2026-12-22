// ux_bytes_offsetof_dest_retain: the slice header is stored through an
// address found with Offsetof in a package variable, and read there after
// the loop.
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

var box struct {
	id   int
	data []byte
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if i == 0 {
			dst := (*[]byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&box)) + unsafe.Offsetof(box.data)))
			*dst = b
		}
		total += tally(b)
	}
	return total*1000 + tally(box.data)
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
