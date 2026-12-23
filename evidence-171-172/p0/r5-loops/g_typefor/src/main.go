package main

import (
	"fmt"
	"reflect"
)

type log[T string | []byte] struct{ lines []T }

func (l *log[T]) Run(n int) {
	for i := 0; i < n; i++ {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		l.lines = append(l.lines, T(b))
	}
}

func main() {
	a := &log[string]{}
	a.Run(3)
	fmt.Printf("%q\n", a.lines)
	b := &log[[]byte]{}
	v := reflect.New(reflect.TypeFor[log[[]byte]]())
	v.MethodByName("Run").Call([]reflect.Value{reflect.ValueOf(3)})
	b.lines = [][]byte((*log[[]byte])(v.UnsafePointer()).lines)
	fmt.Printf("%q\n", b.lines)
}
