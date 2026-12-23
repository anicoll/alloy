// cx_typed_condptr_safe: as the retain twin, but every possible destination is a local
// that dies in the same round.
package main

import "fmt"

type rec struct {
	n   int
	kid *rec
}

var shared = &rec{n: 1}

// load fills every record; only the first round links kids.
func load(items []rec, round int) {
	for j := range items {
		items[j].n = 10*round + j + 1
		if round == 0 {
			items[j].kid = shared
		}
	}
}

func tally(items []rec) int {
	t := 0
	for j := range items {
		t += items[j].n
		if items[j].kid != nil {
			t += 1000 * items[j].kid.n
		}
	}
	return t
}

func run(sizes []int, out *[]rec) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		total += 7 * tally(items)
		load(items, i)
		var tmp, spare []rec
		d := &tmp
		if i == 0 {
			d = &spare
		}
		*d = items
		total += tally(*d)
	}
	return total
}

func main() {
	var kept []rec
	fmt.Println(run([]int{5, 3, 4, 5}, &kept))
	fmt.Println(tally(kept))
}
