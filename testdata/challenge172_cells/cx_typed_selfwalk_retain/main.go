// cx_typed_selfwalk_retain: a loop moves d from a local record to a package-level one;
// the local already holds the new record.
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

// stash stores v and reports its contents.
func stash(v *rec, i int) int {
	total := 0
	loc := rec{kid: v}
	d := &loc
	for j := i; j < 1; j++ {
		d = &root
	}
	d.kid = v
	total += tally(loc.kid)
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
