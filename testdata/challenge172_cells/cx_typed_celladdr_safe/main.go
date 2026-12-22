// cx_typed_celladdr_safe: as the retain twin, but every possible destination is a local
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

var empty []rec

// held is the address of a cell, not a buffer.
var held = &empty

// stash stores v and reports its contents.
func stash(v []rec, i int) int {
	total := 0
	tmp := v
	var none []rec
	d := &none
	var loc *[]rec
	near := &loc
	if i < 3 {
		d = &tmp
	}
	if i == 0 {
		*near = d
	}
	total += tally(*d)
	return total
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		total += 7 * tally(items)
		load(items, i)
		total += stash(items, i)
	}
	return total*100000 + tally(*held)
}

func main() {
	fmt.Println(run([]int{5, 3, 4, 5}))
}
