// The element's address points into the record when S is an array, and to
// another allocation when it is a slice. The slice is used directly, the array
// only through an interface. Both have one source text.
package main

import "fmt"

type rec[S ~[]int | ~[2]int] struct {
	next *rec[S]
	xs   S
}

type log[S ~[]int | ~[2]int] struct{ kept []*int }

func (l *log[S]) run(vs []S) {
	for _, v := range vs {
		r := &rec[S]{xs: v}
		l.kept = append(l.kept, &r.xs[0])
	}
	for _, p := range l.kept {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}

func main() {
	new(log[[]int]).run([][]int{{1, 2}, {3, 4}})
	var x interface{ run([][2]int) } = new(log[[2]int])
	x.run([][2]int{{1, 2}, {3, 4}})
}
