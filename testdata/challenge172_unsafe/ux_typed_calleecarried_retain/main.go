// ux_typed_calleecarried_retain: the record found from its own field
// through two helpers is read one round later.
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

func owner(field **rec) *rec {
	return (*rec)(unsafe.Pointer(uintptr(unsafe.Pointer(field)) - unsafe.Offsetof(rec{}.kid)))
}

func self(r *rec) *rec { return owner(&r.kid) }

func run(sizes []int) int {
	total := 0
	var prev *rec
	for i, n := range sizes {
		r := &rec{name: "item", n: 10*i + n}
		if i == 0 {
			r.kid = shared
		}
		if prev != nil {
			total += 100 * prev.n
		}
		prev = self(r)
		total = total*3 + weigh([]rec{*r})
	}
	return total + prev.n
}

func main() {
	fmt.Println(run([]int{6, 5, 4, 6}))
}
