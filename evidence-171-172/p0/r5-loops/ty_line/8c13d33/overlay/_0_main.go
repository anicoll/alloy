package main

import "fmt"

type R struct {
	n   int
	arr [8]int
}
type A struct{ out []int }
type B struct{ out []*R }

func (a *A) Run(n int) {
	var alloyRec R
	for i := 0; i < n; i++ {
//line x.go:10:1
		alloyRec = R{n: i}
		r := &alloyRec
//line main.go:16:1
		a.out = append(a.out, r.n)

		{
			alloyRec = R{}
		}
	}
}

func (a *B) Run(n int) {
	var alloyRec1 R
	for i := 0; i < n; i++ {
//line x.go:10:1
		alloyRec1 = R{n: i}
		r := &alloyRec1
//line main.go:24:1
		a.out = append(a.out, r)

		{
			alloyRec1 = R{}
		}
	}
}

func main() {
	a := &A{}
	a.Run(3)
	b := &B{}
	var r interface{ Run(int) } = b
	r.Run(3)
	fmt.Println(a.out, b.out[0].n, b.out[1].n, b.out[2].n)
}
