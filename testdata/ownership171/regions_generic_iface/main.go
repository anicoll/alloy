// The instantiation that keeps both buffers runs only through an interface.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type log[T text] struct{ lines []T }

func (l *log[T]) run(n int) {
	for i := range n {
		x := make([]byte, n)
		y := make([]byte, n)
		x[0] = byte('a' + i)
		copy(y, x)
		l.lines = append(l.lines, T(x), T(y))
	}
	fmt.Printf("%q\n", l.lines)
}

type runner interface{ run(int) }

func main() {
	new(log[string]).run(3)
	var r runner = new(log[[]byte])
	r.run(3)
}
