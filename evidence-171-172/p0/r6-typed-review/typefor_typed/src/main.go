package main

import (
	"fmt"
	"reflect"
)

type pair interface{ ~[]int | ~[2]int }
type rec[S pair] struct {
	next *rec[S]
	xs   S
}
type Log[S pair] struct{ Kept []*int }

func (l *Log[S]) Run(vs []S) {
	for _, v := range vs {
		r := &rec[S]{xs: v}
		l.Kept = append(l.Kept, &r.xs[0])
	}
	for _, p := range l.Kept {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}
func main() {
	new(Log[[]int]).Run([][]int{{1, 2}, {3, 4}})
	v := reflect.New(reflect.TypeFor[Log[[2]int]]())
	v.MethodByName("Run").Call([]reflect.Value{reflect.ValueOf([][2]int{{1, 2}, {3, 4}})})
}
