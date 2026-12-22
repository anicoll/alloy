// cx_typed_pickstore_safe: as the retain twin, but every possible destination is a local
// that dies in the same round.
package main

import "fmt"

type rec struct {
	n   int
	kid *rec
}

var shared = &rec{n: 1}

func tally(r *rec) int {
	if r == nil {
		return 0
	}
	if r.kid != nil {
		return r.n + 1000*r.kid.n
	}
	return r.n
}

var kept *rec

// pick returns the address of the local that holds v.
func pick(v *rec, i int) **rec {
	tmp := v
	var none *rec
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

// stash stores v and reports its contents.
func stash(v *rec, i int) int {
	total := 0
	var spare *rec
	d := pick(v, i)
	if i == 0 {
		to := &spare
		*to = *d
	}
	total += tally(*d)
	return total
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		r := &rec{n: n + i}
		if i == 0 {
			r.kid = shared
		}
		total += stash(r, i)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 6}))
}
