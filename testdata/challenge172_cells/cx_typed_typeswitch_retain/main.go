// cx_typed_typeswitch_retain: the destination sits in an interface field and is recovered
// by a type switch.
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

var kept []rec

type handle struct{ at any }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		total += 7 * tally(items)
		load(items, i)
		var tmp []rec
		h := handle{at: &tmp}
		if i == 0 {
			h.at = &kept
		}
		switch d := h.at.(type) {
		case *[]rec:
			*d = items
			total += tally(*d)
		case nil:
			total--
		}
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{5, 3, 4, 5}))
}
