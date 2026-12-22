// nx_t_owner_through_self: the record is first stored in itself and then reached through itself when the owner stores it.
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
	r.self = r
	if r.self.owner.first == nil {
		r.self.owner.first = r.self.self
	}
}

func run() {
	o := &own{}
	for i := range 3 {
		r := &rec{}
		r.n = i + 1
		r.owner = o
		link(r)
	}
	fmt.Println(o.first.n)
}

func main() { run() }
