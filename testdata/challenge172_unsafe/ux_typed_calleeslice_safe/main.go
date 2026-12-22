// ux_typed_calleeslice_safe: the element found from its field belongs to
// the slice of the round and is dropped with it.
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

// load fills every element; only the first round links kids.
func load(items []rec, round int) {
	for j := range items {
		items[j].name = "item"
		items[j].n = 10*round + j
		if round == 0 {
			items[j].kid = shared
		}
	}
}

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

func owner(field *int) *rec {
	return (*rec)(unsafe.Pointer(uintptr(unsafe.Pointer(field)) - unsafe.Offsetof(rec{}.n)))
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		load(items, i)
		owner(&items[1].n).name = "renamed"
		total = total*3 + weigh(items)
	}
	return total
}

func main() {
	fmt.Println(run([]int{6, 5, 4, 6}))
}
