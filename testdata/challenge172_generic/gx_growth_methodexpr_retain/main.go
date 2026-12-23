// gx_growth_methodexpr_retain: the []byte instance is reached through a method expression.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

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

func apply[J joiner](f func(J, [][]string), j J) {
	f(j, rows)
	j.Show()
}

func main() {
	s := &join[string]{}
	s.Rows(rows)
	s.Show()
	apply((*join[raw]).Rows, &join[raw]{})
}
