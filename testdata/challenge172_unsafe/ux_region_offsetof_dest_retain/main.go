// ux_region_offsetof_dest_retain: the second buffer is stored in a field of
// a longer-lived local record through a computed address.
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

type desk struct {
	left, right []byte
}

func put(d *desk, off uintptr, b []byte) {
	*(*[]byte)(unsafe.Pointer(uintptr(unsafe.Pointer(d)) + off)) = b
}

func run(sizes []int) int {
	total := 0
	d := &desk{}
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		if i == 0 {
			put(d, unsafe.Offsetof(d.right), b[:5])
		}
		total = total*3 + tally(a) - tally(b)
	}
	return total*1000 + tally(d.right)
}

func main() {
	fmt.Println(run([]int{24, 20, 18, 24}))
}
