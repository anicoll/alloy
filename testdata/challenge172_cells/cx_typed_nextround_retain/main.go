// cx_typed_nextround_retain: d is moved after the store, so round 0 writes the long-lived
// cell and each later round writes a dead local of the round before.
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
	d := &kept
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
