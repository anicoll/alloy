// The record has a field for a reference. A callee stores it in itself or in
// another record.
package main

import "fmt"

type rec struct {
	n    int
	next *rec
}

var root = &rec{}

func link(r *rec, c bool) {
	to := r
	if c {
		to = root
	}
	to.next = r
}

func main() {
	for i := range 4 {
		r := &rec{n: i}
		if i > 0 {
			fmt.Print(root.next.n, " ")
		}
		link(r, i >= 0)
	}
	fmt.Println()
}
