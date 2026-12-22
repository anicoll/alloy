// The instantiation that keeps the buffer runs only through an interface.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type log[T text] struct{ lines []T }

func (l *log[T]) run(n int) {
	for i := range n {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		l.lines = append(l.lines, T(b))
	}
	fmt.Printf("%q\n", l.lines)
}

type runner interface{ run(int) }

func main() {
	new(log[string]).run(3)
	var r runner = new(log[[]byte])
	r.run(3)
}
