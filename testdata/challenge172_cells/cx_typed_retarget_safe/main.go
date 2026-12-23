// cx_typed_retarget_safe: as the retain twin, but every possible destination is a local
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

var reg struct {
	hits int
	v    *rec
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		r := &rec{n: n + i}
		if i == 0 {
			r.kid = shared
		}
		var tmp, spare *rec
		d := &tmp
		pp := &d
		if i == 0 {
			*pp = &spare
		}
		*d = r
		total += tally(*d)
	}
	return total*100000 + tally(reg.v)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 6}))
}
