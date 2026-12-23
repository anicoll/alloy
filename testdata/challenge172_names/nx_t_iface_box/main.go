// nx_t_iface_box: the record goes into an interface field of a box it points to, and the box outlives the loop.
package main

import "fmt"

type box struct{ v any }

type rec struct {
	n   int
	v   any
	box *box
}

func link(r *rec) {
	if r.box.v == nil {
		r.box.v = r
	}
}

func run() {
	b := &box{}
	for i := range 3 {
		r := &rec{}
		r.n = i + 1
		r.box = b
		link(r)
	}
	fmt.Println(b.v.(*rec).n)
}

func main() { run() }
