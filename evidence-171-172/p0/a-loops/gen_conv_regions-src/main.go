package main

import "fmt"

type text interface{ ~string | ~[]byte }

type log[T text] struct {
	n     int
	lines []T
}

func (l *log[T]) Run() {
	for i := 0; i < l.n; i++ {
		b := make([]byte, l.n)
		c := make([]byte, l.n)
		b[0] = byte('a' + i)
		copy(c, b)
		l.lines = append(l.lines, T(b))
		l.lines = append(l.lines, T(c))
	}
}

func (l *log[T]) Print() { fmt.Printf("%q\n", l.lines) }

type runner interface {
	Run()
	Print()
}

func main() {
	x := &log[string]{n: 3}
	x.Run()
	x.Print()
	var r runner = &log[[]byte]{n: 3}
	r.Run()
	r.Print()
}
