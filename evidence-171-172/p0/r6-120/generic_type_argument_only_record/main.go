package main

import (
	"fmt"
	"reflect"
)

type cell[T []int | [2]int] struct {
	v T
	n int
}
type tape[T []int | [2]int] struct{ Out []*int }

func (t *tape[T]) Run(vs []T) {
	for _, v := range vs {
		c := &cell[T]{v: v}
		t.Out = append(t.Out, &c.v[0])
	}
}

func main() {
	a := &tape[[]int]{}
	a.Run([][]int{{1, 2}, {3, 4}})
	v := reflect.New(reflect.TypeFor[tape[[2]int]]())
	v.MethodByName("Run").Call([]reflect.Value{reflect.ValueOf([][2]int{{1, 2}, {3, 4}})})
	b := v.Interface().(*tape[[2]int])
	fmt.Println(*a.Out[0], *a.Out[1], *b.Out[0], *b.Out[1])
}
