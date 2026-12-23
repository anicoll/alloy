package main

import (
	"fmt"
	"reflect"
)

type log[T string | []byte] struct{ Lines []T }

func (l *log[T]) Run(n int) {
	for i := 0; i < n; i++ {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		l.Lines = append(l.Lines, T(b))
	}
}

func main() {
	a := &log[string]{}
	a.Run(3)
	v := reflect.New(reflect.TypeFor[log[[]byte]]())
	v.MethodByName("Run").Call([]reflect.Value{reflect.ValueOf(3)})
	fmt.Printf("%q %q\n", a.Lines, v.Interface().(*log[[]byte]).Lines)
}
