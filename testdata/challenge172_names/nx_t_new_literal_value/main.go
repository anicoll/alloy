// nx_t_new_literal_value: new takes a composite literal here, not a type, so each record starts with n set.
package main

import "fmt"

type rec struct {
	n    int
	self *rec
}

func link(r *rec) { r.self = r }

func run() {
	proto := rec{n: 1}
	for i := range 3 {
		r := new(rec{n: 7})
		fmt.Println(r.n, r.self == nil)
		link(r)
		r.self.n = i
		fmt.Println(r.n)
	}
	fmt.Println(proto.n)
}

func main() { run() }
