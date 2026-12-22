// gx_typed_closure_retain: a closure inside a generic function holds the loop.
package main

import "fmt"

type rec struct {
	name string
	next *rec
	n    int
}

var anchor = &rec{name: "anchor", n: 1}

// load fills every record. Only round 0 links the anchor.
func load(items []rec, round int) {
	for j := range items {
		items[j].name = "item"
		items[j].n = 10*round + j
		if round == 0 {
			items[j].next = anchor
		}
	}
}

func weigh(items []rec) int {
	t := 0
	for j := range items {
		t = t*3 + len(items[j].name) + items[j].n
		if items[j].next != nil {
			t += 1000 * items[j].next.n
		}
	}
	return t
}

func maker[T [1]rec | []rec]() func(sizes []int) []T {
	return func(sizes []int) (out []T) {
		for i, n := range sizes {
			items := make([]rec, n)
			load(items, i)
			out = append(out, T(items))
		}
		return out
	}
}

func main() {
	for _, v := range maker[[1]rec]()([]int{5, 3, 4}) {
		fmt.Println(weigh(v[:]))
	}
	for _, v := range maker[[]rec]()([]int{5, 3, 4}) {
		fmt.Println(weigh(v))
	}
}
