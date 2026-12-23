// cx_typed_embedded_safe: as the retain twin, but every possible destination is a local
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

type box struct{ v *rec }

func (x *box) set(v *rec) { x.v = v }

var root box

type wrap struct{ *box }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		r := &rec{n: n + i}
		if i == 0 {
			r.kid = shared
		}
		var l, spare box
		o := wrap{&l}
		if i == 0 {
			o.box = &spare
		}
		o.set(r)
		total += tally(o.v)
	}
	return total*100000 + tally(root.v)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 6}))
}
