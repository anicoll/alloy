// ux_bytes_overlay_retain: a struct laid over the middle of the buffer is
// appended to a list read after the loop.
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

type header struct {
	kind uint8
	size uint8
	mark uint16
}

func run(sizes []int) int {
	total := 0
	var seen []*header
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		h := (*header)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + unsafe.Sizeof(header{})))
		h.size = byte(n)
		seen = append(seen, h)
		total += tally(b)
	}
	for _, h := range seen {
		total = total*7 + int(h.kind) + int(h.size)
	}
	return total
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
