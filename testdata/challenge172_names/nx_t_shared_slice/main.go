// nx_t_shared_slice: the slice field shares its array with a table outside the loop.
package main

import "fmt"

type rec struct {
	n    int
	kids []*rec
}

func link(r *rec) { r.kids[r.n] = r }

func run() {
	table := make([]*rec, 3)
	for i := range 3 {
		r := &rec{}
		r.n = i
		r.kids = table[:]
		link(r)
	}
	for _, r := range table {
		fmt.Println(r.n)
	}
}

func main() { run() }
