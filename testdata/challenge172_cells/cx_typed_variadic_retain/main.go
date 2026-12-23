// cx_typed_variadic_retain: a variadic helper returns one of its pointer arguments by index.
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

var reg struct {
	hits int
	v    []rec
}

func nth(k int, ps ...*[]rec) *[]rec {
	return ps[k]
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		total += 7 * tally(items)
		load(items, i)
		var tmp []rec
		d := nth(min(i, 1), &reg.v, &tmp)
		*d = items
		total += tally(*d)
	}
	return total*100000 + tally(reg.v)
}

func main() {
	fmt.Println(run([]int{5, 3, 4, 5}))
}
