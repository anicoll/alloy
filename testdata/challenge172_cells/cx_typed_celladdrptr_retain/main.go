// cx_typed_celladdrptr_retain: the address of the cell is stored through a pointer that
// refers to a local or to the package variable held.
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

var empty *rec

// held is the address of a cell, not a buffer.
var held = &empty

// stash stores v and reports its contents.
func stash(v *rec, i int) int {
	total := 0
	tmp := v
	var none *rec
	d := &none
	if i < 3 {
		d = &tmp
	}
	var loc **rec
	at := &loc
	if i == 0 {
		at = &held
	}
	*at = d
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
	return total*100000 + tally(*held)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 6}))
}
