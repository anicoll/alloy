// ux_typed_atomic_retain: atomic.Pointer holds a record reached through its
// second field.
package main

import (
	"fmt"
	"sync/atomic"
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

var top atomic.Pointer[rec]

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		r := &rec{name: "item", n: 10*i + n}
		if i == 0 {
			r.kid = shared
		}
		if i == 1 {
			top.Store((*rec)(unsafe.Pointer(uintptr(unsafe.Pointer(&r.kid)) - unsafe.Offsetof(r.kid))))
		}
		total = total*3 + weigh([]rec{*r})
	}
	return total*1000 + top.Load().n
}

func main() {
	fmt.Println(run([]int{6, 5, 4, 6}))
}
