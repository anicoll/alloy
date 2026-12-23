// ux_typed_genericnext_retain: a generic step function returns the next
// element; the last one of each round is read in the next round.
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

func step[E any](p *E, k int) *E {
	return (*E)(unsafe.Pointer(uintptr(unsafe.Pointer(p)) + uintptr(k)*unsafe.Sizeof(*p)))
}

func run(sizes []int) int {
	total := 0
	var prev *rec
	for i, n := range sizes {
		items := make([]rec, n)
		load(items, i)
		if prev != nil {
			total += 7 * prev.n
		}
		prev = step(&items[0], 3)
		total = total*3 + weigh(items)
	}
	return total*3 + prev.n
}

func main() {
	fmt.Println(run([]int{6, 5, 4, 6}))
}
