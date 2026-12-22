// cx_typed_helper_retain: an early return in a helper picks which of its two arguments
// the store goes to.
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

var shelf [3]*rec

func where(near, far **rec, i int) **rec {
	if i > 0 {
		return near
	}
	return far
}

// stash stores v and reports its contents.
func stash(v *rec, i int) int {
	total := 0
	var tmp *rec
	d := where(&tmp, &shelf[1], i)
	*d = v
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
	return total*100000 + tally(shelf[1])
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 6}))
}
