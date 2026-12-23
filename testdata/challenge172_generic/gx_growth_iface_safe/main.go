// gx_growth_iface_safe: instances reached through an interface all copy.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

var rows = [][]string{{"alpha", "beta", "gamma-gamma"}, {"one", "two"}, {"xyz", "xyz", "xyz"}}

// join grows one buffer per row and keeps T(buf): a copy for a string, the
// grown storage itself for a byte slice.
type join[T text] struct{ out []T }

func (j *join[T]) Rows(rows [][]string) {
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		j.out = append(j.out, T(buf))
	}
}

func (j *join[T]) Show() {
	for _, v := range j.out {
		fmt.Println(string(v))
	}
}

type joiner interface {
	Rows(rows [][]string)
	Show()
}

type name string

func main() {
	for _, j := range []joiner{&join[string]{}, &join[name]{}} {
		j.Rows(rows)
		j.Show()
	}
}
