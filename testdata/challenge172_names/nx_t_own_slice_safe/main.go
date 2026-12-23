// nx_t_own_slice_safe: the record is appended to its own slice field.
package main

import "fmt"

type rec struct {
	n    int
	kids []*rec
}

func link(r *rec) { r.kids = append(r.kids, r) }

func run() {
	for i := range 3 {
		r := &rec{}
		fmt.Println(r.n, len(r.kids))
		r.n = i + 1
		link(r)
		fmt.Println(r.kids[0].n)
	}
}

func main() { run() }
