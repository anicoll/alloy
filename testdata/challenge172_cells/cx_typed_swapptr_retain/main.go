// cx_typed_swapptr_retain: two pointer variables trade places in round 0 before the store.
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

func run(sizes []int) int {
	total := 0
	var kept *rec
	for i, n := range sizes {
		r := &rec{n: n + i}
		if i == 0 {
			r.kid = shared
		}
		var tmp *rec
		x, y := &tmp, &kept
		if i == 0 {
			x, y = y, x
		}
		*x = r
		total += tally(*x)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 6}))
}
