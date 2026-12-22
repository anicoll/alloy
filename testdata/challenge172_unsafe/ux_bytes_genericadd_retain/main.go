// ux_bytes_genericadd_retain: a generic helper moves the address with
// unsafe.Add; a package variable keeps it.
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

var kept *uint8

func at[T any](p *byte, k int) *T {
	return (*T)(unsafe.Add(unsafe.Pointer(p), k))
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		q := at[uint8](&b[0], 9)
		if i == 0 {
			kept = q
		}
		total += tally(b)
	}
	return total*1000 + int(*kept)
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
