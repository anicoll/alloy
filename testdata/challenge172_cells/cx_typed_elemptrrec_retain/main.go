// cx_typed_elemptrrec_retain: the address of the first element rests in a local cell, is
// read back through a pointer and is kept.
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

var first *rec

func peek(p *rec) int {
	if p == nil {
		return 0
	}
	return p.n
}

// stash stores v and reports its contents.
func stash(v []rec, i int) int {
	total := 0
	tmp := &v[0]
	var none *rec
	d := &none
	if i < 3 {
		d = &tmp
	}
	if i == 0 {
		to := &first
		*to = *d
	}
	total += tally(v)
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
	return total*100000 + peek(first)
}

func main() {
	fmt.Println(run([]int{5, 3, 4, 5}))
}
