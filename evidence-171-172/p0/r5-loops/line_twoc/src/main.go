package main

import "fmt"

type A struct{ out []string }
type B struct{ out [][]byte }

func (a *A) Run(n int) {
	for i := 0; i < n; i++ {
//line x.go:10:1
		b := make([]byte, n)
//line main.go:12
		b[0] = byte('a' + i)
		a.out = append(a.out, string(b))
	}
}

func (a *B) Run(n int) {
	for i := 0; i < n; i++ {
//line x.go:10:1
		b := make([]byte, n)
//line main.go:22
		b[0] = byte('a' + i)
		a.out = append(a.out, b)
	}
}

func main() {
	a := &A{}
	a.Run(3)
	b := &B{}
	var r interface{ Run(int) } = b
	r.Run(3)
	fmt.Printf("%q %q\n", a.out, b.out)
}
