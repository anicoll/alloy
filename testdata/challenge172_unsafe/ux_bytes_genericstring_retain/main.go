// ux_bytes_genericstring_retain: a generic helper returns a string over the
// moved storage, and the string is read after the loop.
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

type text interface{ ~string }

func label[S text](b []byte, off, n int) S {
	return S(unsafe.String((*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0]))+uintptr(off))), n))
}

func run(sizes []int) int {
	total := 0
	head := ""
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		if s := label[string](b, i, 5); i == 0 {
			head = s
		}
		total += tally(b)
	}
	fmt.Println(head)
	return total
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
