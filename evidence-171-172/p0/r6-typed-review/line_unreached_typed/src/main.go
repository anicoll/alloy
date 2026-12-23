package main

import "fmt"

type rec struct {
	n    int
	next *rec
	xs   []int
}
type runner interface{ run() }
type T struct{}

var recs []*rec
var xs [][]int

func link(r *rec) { r.next = r }
func (T) run() {
	for i := range 3 {
//line x.go:10:3
		r := &rec{n: i}
		link(r)
		recs = append(recs, r.next)
	}
}
func b() {
	for i := range 3 {
//line x.go:10:3
		r := &rec{n: i, xs: []int{i}}
		xs = append(xs, r.xs)
	}
}
func main() {
	var r runner = T{}
	r.run()
	b()
	for _, r := range recs {
		fmt.Print(r.n, " ")
	}
	fmt.Println(xs)
}
