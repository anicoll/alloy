// nx_t_owner_first: link stores the record in the owner it points to, and the owner outlives the loop.
package main

import "fmt"

type rec struct {
	n     int
	self  *rec
	child *kid
	owner *own
}

type kid struct{ parent *rec }

type own struct {
	last  *rec
	first *rec
}

func link(r *rec) {
	if r.owner.first == nil {
		r.owner.first = r
	}
	r.owner.last = r
}

func run() {
	o := &own{}
	for i := range 3 {
		r := &rec{}
		r.n = i + 1
		r.owner = o
		link(r)
	}
	fmt.Println(o.first.n, o.last.n)
}

func main() { run() }
