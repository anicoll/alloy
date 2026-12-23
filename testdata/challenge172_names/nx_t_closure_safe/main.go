// nx_t_closure_safe: a closure over the record is stored in the record.
package main

import "fmt"

type rec struct {
	n   int
	get func() int
	reg *registry
}

type registry struct{ all []func() int }

func link(r *rec) { r.get = func() int { return r.n } }

func run() {
	for i := range 3 {
		r := &rec{}
		fmt.Println(r.n, r.get == nil)
		link(r)
		r.n = i + 1
		fmt.Println(r.get())
	}
}

func main() { run() }
