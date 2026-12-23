// cx_typed_pickround_retain: the pointer that a callee returned in round 0 is loaded in
// round 1, when that buffer must still be intact.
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

// pick returns the address of the local that holds v.
func pick(v []rec, i int) *[]rec {
	tmp := v
	var none []rec
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func run(sizes []int) int {
	total := 0
	prev := new([]rec)
	for i, n := range sizes {
		items := make([]rec, n)
		total += 7 * tally(items)
		load(items, i)
		d := pick(items, i)
		if i == 1 {
			total += tally(*prev)
		}
		prev = d
		total += tally(*d)
	}
	return total
}

func main() {
	fmt.Println(run([]int{5, 3, 4, 5}))
}
