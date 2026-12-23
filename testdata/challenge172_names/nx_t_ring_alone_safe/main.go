// nx_t_ring_alone_safe: the record is a circular list of one and is dropped.
package main

import "fmt"

type rec struct {
	n          int
	next, prev *rec
}

func link(r *rec) { r.next, r.prev = r, r }

func run() {
	for i := range 3 {
		r := &rec{}
		fmt.Println(r.n, r.next == nil)
		r.n = i + 1
		link(r)
		fmt.Println(r.next.prev.next.n)
	}
}

func main() { run() }
