// A callee stores the record in its own field. Loading the field gives the
// record back.
package main

import "fmt"

type rec struct {
	n    int
	next *rec
}

var kept []*rec

func link(r *rec) { r.next = r }

func main() {
	for i := range 3 {
		r := &rec{n: i}
		link(r)
		kept = append(kept, r.next)
	}
	for _, r := range kept {
		fmt.Print(r.n, " ")
	}
	fmt.Println()
}
