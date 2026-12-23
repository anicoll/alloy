package main

import "fmt"

type rec struct {
	n   int
	pad [8]int
}
type copies struct{ out []int }
type holds struct{ out []*rec }

func (a *copies) run(n int) {
	for i := 0; i < n; i++ {
//line shared.go:10:1
		r := &rec{n: i}
//line main.go:101:1
		a.out = append(a.out, r.n)
	}
}

func (a *holds) run(n int) {
	for i := 0; i < n; i++ {
//line shared.go:10:1
		r := &rec{n: i}
//line main.go:201:1
		a.out = append(a.out, r)
	}
}

func main() {
	a, b := &copies{}, &holds{}
	a.run(3)
	var r interface{ run(int) } = b
	r.run(3)
	fmt.Println(a.out, b.out[0].n, b.out[1].n, b.out[2].n)
}
