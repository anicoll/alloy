// nx_t_self_field_safe: link stores the record in its own field and nothing else can reach it.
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

func link(r *rec) { r.self = r }

func depth(r *rec) int { return r.self.self.n }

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
