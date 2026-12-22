// gx_growth_note_retain: the grown buffer goes to a generic function that keeps it for one type argument.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

var rows = [][]string{{"alpha", "beta", "gamma-gamma"}, {"one", "two"}, {"xyz", "xyz", "xyz"}}

func note[T text](dst *[]T, b []byte) int {
	*dst = append(*dst, T(b))
	return len(b)
}

type log[T text] struct {
	n   int
	out []T
}

func (l *log[T]) Rows(rows [][]string) {
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		l.n += note(&l.out, buf)
	}
}

type rower interface{ Rows(rows [][]string) }

func main() {
	s := &log[string]{}
	s.Rows(rows)
	fmt.Println(s.n, s.out)
	r := &log[raw]{}
	var x rower = r
	x.Rows(rows)
	for _, v := range r.out {
		fmt.Println(string(v))
	}
}
