// ux_typed_containerof_retain: a helper goes from the address of a field
// back to its record, which is kept in a map.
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

var byRound = map[int]*rec{}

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
		byRound[i] = owner(&r.n)
		total = total*3 + weigh([]rec{*r})
	}
	return total*1000 + byRound[0].n*100 + byRound[1].n
}

func main() {
	fmt.Println(run([]int{6, 5, 4, 6}))
}
