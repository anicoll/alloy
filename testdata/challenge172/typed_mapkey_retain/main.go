// typed_mapkey_retain: a callee uses the address of an element as a map key.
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

var index = map[*rec]int{}

func note(r *rec, i int) { index[r] = i }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		load(items, i)
		note(&items[0], i)
		total += weigh(items)
	}
	for r := range index {
		total += 100000 * r.n
	}
	fmt.Println(len(index))
	return total
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 5}))
}
