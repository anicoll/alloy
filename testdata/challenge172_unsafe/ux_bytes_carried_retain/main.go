// ux_bytes_carried_retain: only a local variable holds the moved address,
// and the next round reads it after filling its own buffer.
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

func run(sizes []int) int {
	total := 0
	var prev *byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if prev != nil {
			total = total*3 + int(*prev)
		}
		prev = (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + uintptr(n) - 1))
	}
	return total*3 + int(*prev)
}

func main() {
	fmt.Println(run([]int{48, 48, 48, 48}))
}
