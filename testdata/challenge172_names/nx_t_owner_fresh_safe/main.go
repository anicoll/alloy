// nx_t_owner_fresh_safe: as nx_t_owner_first, but the owner is made in the iteration.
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
	r.owner = &own{}
	r.owner.first = r
	r.owner.last = r
}

func depth(r *rec) int { return r.owner.first.n + r.owner.last.n }

func run() {
	for i := range 3 {
		r := &rec{}
		fmt.Println(r.n, r.self == nil, r.child == nil)
		r.n = i + 1
		link(r)
		fmt.Println(depth(r))
	}
}

func main() { run() }
