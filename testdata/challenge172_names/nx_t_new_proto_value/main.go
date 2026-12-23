// nx_t_new_proto_value: new takes a variable here, not a type, so each record starts as a copy of proto.
package main

import "fmt"

type rec struct {
	n    int
	self *rec
}

func link(r *rec) { r.self = r }

func run() {
	proto := rec{n: 7}
	for i := range 3 {
		r := new(proto)
		fmt.Println(r.n, r.self == nil)
		link(r)
		r.self.n = i
		fmt.Println(r.n)
	}
	fmt.Println(proto.n)
}

func main() { run() }
