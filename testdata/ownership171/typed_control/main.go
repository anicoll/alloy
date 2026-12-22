// The positive control: records and a slice of references whose every use ends
// with the iteration. The child a record points to may outlive it.
package main

import "fmt"

type child struct{ name string }

type rec struct {
	name string
	n    int
	c    *child
}

type node[T any] struct {
	v    T
	next *node[T]
}

// values is right in every instantiation, and each one is called.
func values[T any](vs []T) (out []T) {
	for _, v := range vs {
		n := &node[T]{v: v}
		if n.next == nil {
			out = append(out, n.v)
		}
	}
	return out
}

func size(r *rec) int { return len(r.name) + r.n }

func main() {
	out := ""
	var kept []*child
	for i := range 4 {
		r := &rec{name: fmt.Sprint(i), c: &child{name: "c"}}
		if i%2 == 0 {
			r.n = i
		}
		r.c.name += r.name
		kept = append(kept, r.c)
		out += fmt.Sprint(size(r), " ")
	}
	for i := range 4 {
		ps := make([]*rec, i+1)
		for _, p := range ps {
			if p != nil {
				out += "stale "
			}
		}
		ps[i] = &rec{name: "p"}
		out += ps[i].name
	}
	for _, c := range kept {
		out += " " + c.name
	}
	fmt.Println(out, values([]string{"x", "y"}), values([]int{1, 2}))
}
