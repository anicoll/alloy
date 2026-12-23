// A callee keeps the address of an element: of an array in the record, and of
// a slice of records.
package main

import "fmt"

type rec struct {
	name string
	a    [2]int
}

var kept []*int

func keep(p *int)          { kept = append(kept, p) }
func second(r *rec)        { keep(&r.a[1]) }
func first(rs []rec)       { keep(&rs[0].a[0]) }
func fill(rs []rec, i int) { rs[0].a[0] = i }

func main() {
	for i := range 3 {
		r := &rec{name: "r"}
		r.a[1] = i
		second(r)
	}
	for i := range 3 {
		rs := make([]rec, i+1)
		fill(rs, 10+i)
		first(rs)
	}
	for _, p := range kept {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}
