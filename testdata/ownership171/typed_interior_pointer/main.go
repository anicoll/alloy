// A callee keeps the address of a field.
package main

import "fmt"

type rec struct {
	name string
	n    int
	next *rec
}

var kept []*int

func field(r *rec) *int { return &r.n }
func keep(p *int)       { kept = append(kept, p) }

func main() {
	for i := range 3 {
		r := &rec{name: "r", n: i}
		keep(field(r))
	}
	for _, p := range kept {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}
