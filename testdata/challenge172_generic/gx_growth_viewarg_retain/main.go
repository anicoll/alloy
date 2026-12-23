// gx_growth_viewarg_retain: a type argument with a keeping method receives the grown buffer.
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

type tail struct{ all [][]byte }

func (t *tail) visit(b []byte) { t.all = append(t.all, b[1:]) }

func each[V visitor](v V, rows [][]string) {
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		v.visit(buf)
	}
}

type task interface{ start(rows [][]string) }

type run[V visitor] struct{ v V }

func (r run[V]) start(rows [][]string) { each(r.v, rows) }

func main() {
	s := &sum{}
	each(s, rows)
	fmt.Println(s.n)
	t := &tail{}
	tasks := []task{run[*tail]{t}}
	tasks[0].start(rows)
	for _, b := range t.all {
		fmt.Println(string(b))
	}
}
