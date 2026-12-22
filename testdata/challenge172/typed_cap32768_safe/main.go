// typed_cap32768_safe: as typed_plain_safe with lengths on both sides of 32768, which
// is 1 MiB of these 32-byte records.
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
		items := make([]rec, n)
		total += 7 * weigh(items)
		load(items, i)
		total += weigh(items)
	}
	return total
}

func main() {
	fmt.Println(run([]int{32768, 5, 32767, 32769, 7, 32768}))
}
