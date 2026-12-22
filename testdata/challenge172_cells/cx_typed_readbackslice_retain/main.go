// cx_typed_readbackslice_retain: the value is read back through a pointer to one of two
// locals and that result is stored in the long-lived cell.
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

// stash stores v and reports its contents.
func stash(v []rec, i int, far *[]rec) int {
	total := 0
	tmp := v
	var none []rec
	d := &none
	if i < 3 {
		d = &tmp
	}
	if i == 0 {
		to := far
		*to = *d
	}
	total += tally(*d)
	return total
}

func run(sizes []int) int {
	total := 0
	var kept []rec
	for i, n := range sizes {
		items := make([]rec, n)
		total += 7 * tally(items)
		load(items, i)
		total += stash(items, i, &kept)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{5, 3, 4, 5}))
}
