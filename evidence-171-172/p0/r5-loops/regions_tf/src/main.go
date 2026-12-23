package main

import (
	"fmt"
	"reflect"
)


type log[T string | []byte] struct{ lines []T }

func (l *log[T]) Run(n int) {
	for i := range n {
		x := make([]byte, n)
		y := make([]byte, n)
		x[0] = byte('a' + i)
		copy(y, x)
		l.lines = append(l.lines, T(x), T(y))
	}
	fmt.Printf("%q\n", l.lines)
}

func main() {
	new(log[string]).Run(3)
	v := reflect.New(reflect.TypeFor[log[[]byte]]())
	v.MethodByName("Run").Call([]reflect.Value{reflect.ValueOf(3)})
}
