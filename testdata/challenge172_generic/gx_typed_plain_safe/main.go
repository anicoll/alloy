// gx_typed_plain_safe: a plain slice of records, no generics anywhere.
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

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		total += 7 * weigh(items)
		load(items, i)
		total += weigh(items)
	}
	return total
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 5}))
}
