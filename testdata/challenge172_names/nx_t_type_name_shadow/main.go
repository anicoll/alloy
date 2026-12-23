// nx_t_type_name_shadow: rec names another type inside run than it does in the package.
package main

import "fmt"

type rec struct {
	n    int
	self *rec
}

func newRec() *rec {
	r := &rec{n: 1}
	r.self = r
	return r
}

func run(sizes []int) {
	type rec struct {
		n    int
		next *rec
		tag  *string
	}
	s := "tag"
	for i, n := range sizes {
		items := make([]rec, n)
		fmt.Println(items[0].n, items[0].next == nil, items[0].tag == nil)
		items[0].n = i + 1
		items[0].next = &items[0]
		items[0].tag = &s
	}
}

func main() {
	run([]int{2, 2, 1})
	fmt.Println(newRec().self.n)
}
