// The only mention of log[[]byte] is a type argument of reflect.TypeFor. Its run
// keeps both members of the cohort; that of log[string] copies them.
package main

import (
	"fmt"
	"reflect"
)

type log[T string | []byte] struct{ Lines []T }

func (l *log[T]) Run(n int) {
	for i := range n {
		x := make([]byte, n)
		y := make([]byte, n)
		x[0] = byte('a' + i)
		copy(y, x)
		l.Lines = append(l.Lines, T(x), T(y))
	}
	fmt.Printf("%q\n", l.Lines)
}

func main() {
	new(log[string]).Run(3)
	v := reflect.New(reflect.TypeFor[log[[]byte]]())
	v.MethodByName("Run").Call([]reflect.Value{reflect.ValueOf(3)})
}
