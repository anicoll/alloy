// typed_child_retain: the first child of every round is saved. The slice itself
// is dead at the end of the round.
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
	var kids []*rec
	for i, n := range sizes {
		items := make([]rec, n)
		for j := range items {
			k := &rec{n: 10*i + j, kid: shared}
			items[j].kid = k
		}
		total += weigh(items)
		kids = append(kids, items[0].kid)
	}
	for _, k := range kids {
		total = total*100 + k.n
	}
	return total
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 5}))
}
