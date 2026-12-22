// gx_growth_rangefunc_retain: the growing loop ranges over a generic iterator.
package main

import (
	"fmt"
	"iter"
)

type text interface{ ~string | ~[]byte }

type raw []byte

var rows = [][]string{{"alpha", "beta", "gamma-gamma"}, {"one", "two"}, {"xyz", "xyz", "xyz"}}

func each[E any](xs []E) iter.Seq[E] {
	return func(yield func(E) bool) {
		for _, x := range xs {
			if !yield(x) {
				return
			}
		}
	}
}

type col[T text] struct{ out []T }

func (c *col[T]) add(rows [][]string) {
	for row := range each(rows) {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		c.out = append(c.out, T(buf))
	}
}

func main() {
	s := &col[string]{}
	s.add(rows)
	fmt.Println(s.out)
	r := &col[raw]{}
	add := r.add
	add(rows)
	for _, v := range r.out {
		fmt.Println(string(v))
	}
}
