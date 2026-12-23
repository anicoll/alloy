package main

import (
	"fmt"
)

type rec[T any] struct {
	v T
	n int
}

type log[T []int | [2]int] struct{ out []*int }

func (l *log[T]) Run(n int) {
	var alloyRec rec[T]
	for i := range n {
		alloyRec = rec[T]{v: mk[T](i)}
		r := &alloyRec
		r.n = i
		p := &r.v[0]
		l.out = append(l.out, p)

		{
			alloyRec = rec[T]{}
		}
	}
	for _, p := range l.out {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}

func mk[T []int | [2]int](i int) T {
	var t T
	switch x := any(&t).(type) {
	case *[]int:
		*x = []int{i, i}
	case *[2]int:
		*x = [2]int{i, i}
	}
	return t
}

func main() {
	new(log[[]int]).Run(3)
	var r interface{ Run(int) } = new(log[[2]int])
	r.Run(3)
}
