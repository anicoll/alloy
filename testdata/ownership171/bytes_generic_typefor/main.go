// The only mention of log[[]byte] is a type argument of reflect.TypeFor. Its run
// keeps every buffer; that of log[string] copies it.
package main

import (
	"fmt"
	"reflect"
)

type log[T string | []byte] struct{ Lines []T }

func (l *log[T]) Run(n int) {
	for i := range n {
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
	fmt.Printf("%q %q\n", a.Lines, v.Elem().Field(0).Interface())
}
