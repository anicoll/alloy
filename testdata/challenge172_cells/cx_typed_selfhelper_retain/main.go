// cx_typed_selfhelper_retain: a helper returns the new record or the package-level one,
// and the new record is linked under the result.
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
	d := parent(v, &root, i)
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
