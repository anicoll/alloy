// nx_t_pointer_to_slot: the record holds the address of a variable outside the loop and stores itself there.
package main

import "fmt"

type rec struct {
	n    int
	slot **rec
}

func link(r *rec) {
	if *r.slot == nil {
		*r.slot = r
	}
}

func run() {
	var first *rec
	for i := range 3 {
		r := &rec{}
		r.n = i + 1
		r.slot = &first
		link(r)
	}
	fmt.Println(first.n)
}

func main() { run() }
