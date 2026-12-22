// nx_t_child_parent_safe: the child is made in the iteration and points back at its parent.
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
	r.child = &kid{}
	r.child.parent = r
}

func depth(r *rec) int { return r.child.parent.n * 10 }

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
