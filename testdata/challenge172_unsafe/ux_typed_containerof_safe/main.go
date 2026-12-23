// ux_typed_containerof_safe: the record reached from its field is only read
// in the round.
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

func owner(field *int) *rec {
	return (*rec)(unsafe.Pointer(uintptr(unsafe.Pointer(field)) - unsafe.Offsetof(rec{}.n)))
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		r := &rec{name: "item", n: 10*i + n}
		if i == 0 {
			r.kid = shared
		}
		o := owner(&r.n)
		o.n++
		total = total*3 + r.n + len(o.name)
		if o.kid != nil {
			total += 1000
		}
	}
	return total
}

func main() {
	fmt.Println(run([]int{6, 5, 4, 6}))
}
