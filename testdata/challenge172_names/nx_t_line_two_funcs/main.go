// nx_t_line_two_funcs: two functions claim one position; the second keeps its records.
package main

import "fmt"

type rec struct {
	n    int
	self *rec
}

func link(r *rec) { r.self = r }

func total() (t int) {
	for i := range 3 {
//line rec.y:4:1
		r := &rec{}
		link(r)
		r.n += i
		t = t*10 + r.self.n
	}
	return t
}

func keepAll() (out []*rec) {
	for i := range 3 {
//line rec.y:4:1
		r := &rec{}
		link(r)
		r.n += i
		out = append(out, r.self)
	}
	return out
}

func main() {
	fmt.Println(total())
	for _, r := range keepAll() {
		fmt.Println(r.n)
	}
}
