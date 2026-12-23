// ux_typed_offsetof_retain: the address of a field, found with Offsetof, is
// read after the loop.
package main

import (
	"fmt"
	"unsafe"
)

type rec struct {
	name string
	kid  *rec
	n    int
}

var shared = &rec{name: "shared", n: 1}

func weigh(items []rec) int {
	t := 0
	for j := range items {
		t += len(items[j].name) + items[j].n
		if items[j].kid != nil {
			t += 1000 * items[j].kid.n
		}
	}
	return t
}

var kept *int

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		r := &rec{name: "item", n: 10*i + n}
		if i == 0 {
			r.kid = shared
		}
		if i == 0 {
			kept = (*int)(unsafe.Pointer(uintptr(unsafe.Pointer(r)) + unsafe.Offsetof(r.n)))
		}
		total = total*3 + weigh([]rec{*r})
	}
	return total*1000 + *kept
}

func main() {
	fmt.Println(run([]int{6, 5, 4, 6}))
}
