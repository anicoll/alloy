// nx_t_iface_field_safe: an interface field of the record holds the record.
package main

import "fmt"

type box struct{ v any }

type rec struct {
	n   int
	v   any
	box *box
}

func link(r *rec) { r.v = r }

func run() {
	for i := range 3 {
		r := &rec{}
		fmt.Println(r.n, r.v == nil)
		r.n = i + 1
		link(r)
		fmt.Println(r.v.(*rec).n)
	}
}

func main() { run() }
