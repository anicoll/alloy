// ux_typed_len_mixed_safe: '\x05'<<s>>s-1 is an int expression: four
// records whatever s is, although 5<<30 does not fit in a rune.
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
		s := uint8(n)
		items := make([]rec, '\x05'<<s>>s-1)
		total = total*7 + len(items) + 100*weigh(items)
		load(items, i)
		total += weigh(items) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{0, 30, 35, 2}))
}
