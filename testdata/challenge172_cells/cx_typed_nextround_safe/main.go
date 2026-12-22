// cx_typed_nextround_safe: every cell that d points to is dead after the round that wrote it.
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

func run(sizes []int) int {
	total := 0
	d := new(*rec)
	for i, n := range sizes {
		r := &rec{n: n + i}
		if i == 0 {
			r.kid = shared
		}
		var tmp *rec
		*d = r
		total += tally(*d)
		d = &tmp
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 6}))
}
