// Only a generic function of another module calls log[[]byte].Run, which keeps
// every buffer. That module is loaded without bodies.
package main

import (
	"fmt"

	"example.com/runner"
)

type log[T string | []byte] struct{ lines []T }

func (l *log[T]) Run(n int) {
	for i := range n {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		l.lines = append(l.lines, T(b))
	}
}

func main() {
	a, b := &log[string]{}, &log[[]byte]{}
	a.Run(3)
	runner.All(b, 3)
	fmt.Printf("%q %q\n", a.lines, b.lines)
}
