// The record is kept only as a map key.
package main

import "fmt"

type rec struct {
	name string
	next *rec
}

var seen = map[*rec]bool{}

func note(r *rec) { seen[r] = true }

func main() {
	for i := range 3 {
		r := &rec{name: fmt.Sprint(i)}
		note(r)
	}
	fmt.Println(len(seen))
}
