// gx_typed_tag_safe: a generic method whose type parameter has nothing to do with the records.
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

type group[K comparable] struct{ key K }

func (g group[K]) Total(want K, sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		total += 7 * weigh(items)
		load(items, i)
		if g.key == want {
			total += weigh(items)
		}
	}
	return total
}

type totaller interface {
	Total(want string, sizes []int) int
}

func main() {
	fmt.Println(group[int]{4}.Total(4, []int{5, 3, 4}))
	var t totaller = group[string]{"k"}
	fmt.Println(t.Total("k", []int{5, 3, 4}))
}
