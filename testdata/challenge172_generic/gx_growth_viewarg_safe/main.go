// gx_growth_viewarg_safe: type arguments whose methods only read the grown buffer.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var rows = [][]string{{"alpha", "beta", "gamma-gamma"}, {"one", "two"}, {"xyz", "xyz", "xyz"}}

type visitor interface{ visit(b []byte) }

type sum struct{ n int }

func (s *sum) visit(b []byte) { s.n = s.n*3 + tally(b) }

type size struct{ n int }

func (s *size) visit(b []byte) { s.n = s.n*3 + len(b) }

func each[V visitor](v V, rows [][]string) {
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		v.visit(buf)
	}
}

func main() {
	s, z := &sum{}, &size{}
	each(s, rows)
	each(z, rows)
	fmt.Println(s.n, z.n)
}
