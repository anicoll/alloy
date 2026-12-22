// cx_typed_listwalk_safe: as the retain twin, but every possible destination is a local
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

type cell struct {
	v    *rec
	next *cell
}

var root cell

// stash stores v and reports its contents.
func stash(v *rec, i int) int {
	total := 0
	var spare cell
	head := cell{next: &spare}
	c := &head
	for j := i; j < 1; j++ {
		c = c.next
	}
	c.v = v
	total += tally(c.v)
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
	return total*100000 + tally(root.v)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 6}))
}
