// The record is kept three calls down.
package main

import "fmt"

type rec struct {
	name string
	next *rec
}

var kept []*rec

func a(r *rec) { c(r) }
func c(r *rec) { d(r) }
func d(r *rec) { kept = append(kept, r) }

func main() {
	for i := range 3 {
		r := &rec{name: fmt.Sprint(i)}
		a(r)
	}
	for _, r := range kept {
		fmt.Print(r.name, " ")
	}
	fmt.Println()
}
