// nx_t_new_value: new copies the variable base, which hides a type of that name, so the record does not start at zero.
package main

import "fmt"

type base struct {
	n    int
	self *base
}

func link(b *base) { b.self = b }

func run() {
	base := base{n: 7}
	for i := range 3 {
		r := new(base)
		fmt.Println(r.n, r.self == nil)
		link(r)
		r.self.n = i
		fmt.Println(r.n)
	}
}

func main() { run() }
