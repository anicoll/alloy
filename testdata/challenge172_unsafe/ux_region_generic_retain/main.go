// ux_region_generic_retain: a generic helper moves and converts the
// address; the result is a field of a kept struct.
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

type pair[T any] struct{ lo, hi *T }

func split[T any](b []byte) pair[T] {
	p := unsafe.Pointer(&b[0])
	var t T
	return pair[T]{(*T)(p), (*T)(unsafe.Pointer(uintptr(p) + unsafe.Sizeof(t)))}
}

func run(sizes []int) int {
	total := 0
	var kept pair[uint32]
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		ends := split[uint32](b)
		if i == 0 {
			kept.hi = ends.hi
		}
		total = total*3 + tally(a) - tally(b)
	}
	return total*1000 + int(*kept.hi&0xff)
}

func main() {
	fmt.Println(run([]int{24, 20, 18, 24}))
}
