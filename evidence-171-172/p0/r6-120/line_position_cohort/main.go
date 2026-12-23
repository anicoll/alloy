package main

import "fmt"

type copies struct{ out []string }
type holds struct{ out [][]byte }

func (a *copies) run(n int) {
	for i := 0; i < n; i++ {
//line shared.go:10:1
		x := make([]byte, 2)
		b := make([]byte, n)
//line main.go:101:1
		b[0] = byte('a' + i)
		x[0] = b[0]
		copy(b[1:], x)
		a.out = append(a.out, string(b))
	}
}

func (a *holds) run(n int) {
	for i := 0; i < n; i++ {
//line shared.go:10:1
		x := make([]byte, 2)
		b := make([]byte, n)
//line main.go:201:1
		b[0] = byte('a' + i)
		x[0] = b[0]
		copy(b[1:], x)
		a.out = append(a.out, b)
	}
}

func main() {
	a, b := &copies{}, &holds{}
	a.run(3)
	var r interface{ run(int) } = b
	r.run(3)
	fmt.Printf("%q %q\n", a.out, b.out)
}
