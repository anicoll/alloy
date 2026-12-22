// ux_typed_overlay_retain: a type with the same layout is laid over the
// record and kept by a method receiver.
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

type face struct {
	label string
	next  *rec
	score int
}

type board struct{ top *face }

func (b *board) pin(p unsafe.Pointer) { b.top = (*face)(unsafe.Pointer(uintptr(p) + 0)) }

func run(sizes []int) int {
	total := 0
	b := &board{}
	for i, n := range sizes {
		r := &rec{name: "item", n: 10*i + n}
		if i == 0 {
			r.kid = shared
		}
		if i == 0 {
			b.pin(unsafe.Pointer(r))
		}
		total = total*3 + weigh([]rec{*r})
	}
	return total*1000 + b.top.score
}

func main() {
	fmt.Println(run([]int{6, 5, 4, 6}))
}
