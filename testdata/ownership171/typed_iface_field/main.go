// A callee stores the record in its own interface field.
package main

import "fmt"

type rec struct {
	n int
	v any
}

var kept []any

func link(r *rec) { r.v = r }

func main() {
	for i := range 3 {
		r := &rec{n: i}
		link(r)
		kept = append(kept, r.v)
	}
	for _, v := range kept {
		fmt.Print(v.(*rec).n, " ")
	}
	fmt.Println()
}
