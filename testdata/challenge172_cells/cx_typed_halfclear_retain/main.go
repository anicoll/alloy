// cx_typed_halfclear_retain: a store of nil through d clears tmp in every round but the
// first, where tmp still holds the buffer.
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

// stash stores v and reports its contents.
func stash(v *rec, i int) int {
	total := 0
	tmp := v
	var none *rec
	d := &tmp
	if i == 0 {
		d = &none
	}
	*d = nil
	if tmp != nil {
		to := &reg.v
		*to = tmp
	}
	total += tally(tmp)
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
	return total*100000 + tally(reg.v)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 6}))
}
