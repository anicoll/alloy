// The record itself is appended to a slice that outlives the loop.
package main

import "fmt"

type rec struct {
	n    int
	next *rec
}

func add(rs []*rec, r *rec) []*rec { return append(rs, r) }

func main() {
	var kept []*rec
	for i := range 3 {
		r := &rec{n: i}
		kept = add(kept, r)
	}
	for _, r := range kept {
		fmt.Print(r.n, " ")
	}
	fmt.Println()
}
