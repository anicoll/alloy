// ux_bytes_reflectptr_retain: reflect.Value.Pointer converted back in the
// same expression is a documented pattern; the result is read after the
// loop.
package main

import (
	"fmt"
	"reflect"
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
		if i == 0 {
			kept = (*byte)(unsafe.Add(unsafe.Pointer(reflect.ValueOf(b).Pointer()), 1))
		}
		total += tally(b)
	}
	return total*1000 + int(*kept)
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
