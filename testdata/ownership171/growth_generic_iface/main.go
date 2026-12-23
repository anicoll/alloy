// The loop is right for the instantiation that a static call reaches. The
// other one runs only through an interface.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type log[T text] struct{ lines []T }

func (l *log[T]) run(in []T) {
	for _, s := range in {
		var b []byte
		b = append(b, s...)
		b = append(b, ';')
		l.lines = append(l.lines, T(string(b)))
	}
	fmt.Printf("%q\n", l.lines)
}

type runner interface{ run([][]byte) }

func main() {
	new(log[string]).run([]string{"a", "b"})
	var r runner = new(log[[]byte])
	r.run([][]byte{{'c'}, {'d'}})
}
