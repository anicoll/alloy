// cx_typed_selfhelper_safe: as the retain twin, but every possible destination is a local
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

var root rec

func parent(a, b *rec, i int) *rec {
	if i > 0 {
		return a
	}
	return b
}

// stash stores v and reports its contents.
func stash(v *rec, i int) int {
	total := 0
	var spare rec
	d := parent(v, &spare, i)
	d.kid = v
	total += v.n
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
	return total*100000 + tally(root.kid)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 6}))
}
