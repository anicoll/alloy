// nx_t_closure_registry: the closure stored in the record is also appended to a registry the record points to.
package main

import "fmt"

type rec struct {
	n   int
	get func() int
	reg *registry
}

type registry struct{ all []func() int }

func link(r *rec) {
	r.get = func() int { return r.n }
	r.reg.all = append(r.reg.all, r.get)
}

func run() {
	reg := &registry{}
	for i := range 3 {
		r := &rec{}
		r.n = i + 1
		r.reg = reg
		link(r)
	}
	for _, f := range reg.all {
		fmt.Println(f())
	}
}

func main() { run() }
