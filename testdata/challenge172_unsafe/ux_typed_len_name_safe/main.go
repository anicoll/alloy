// ux_typed_len_name_safe: the length uses variables that have the names
// Alloy gives to its own.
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
	for i, n := range sizes {
		alloyN, alloyBuf := n, 1
		items := make([]rec, alloyN+alloyBuf)
		total = total*7 + len(items) + cap(items) + 100*weigh(items)
		load(items, i)
		total += weigh(items) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{6, 5, 4, 6}))
}
