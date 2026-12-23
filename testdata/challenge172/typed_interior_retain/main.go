// typed_interior_retain: the address of a field of the first element is saved.
package main

import "fmt"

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

func run(sizes []int) int {
	total := 0
	var pins []*int
	for i, n := range sizes {
		items := make([]rec, n)
		load(items, i)
		pins = append(pins, &items[0].n)
	}
	for _, p := range pins {
		total = total*100 + *p
	}
	return total
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 5}))
}
