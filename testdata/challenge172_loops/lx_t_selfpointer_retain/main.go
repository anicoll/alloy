// lx_t_selfpointer_retain: the record points to itself, and only that inner
// pointer is saved.
package main

import "fmt"

type rec struct {
	self *rec
	n    int
}

func main() {
	var kept []*rec
	for i := range 3 {
		r := new(rec)
		r.self = r
		r.n = i + 5
		kept = append(kept, r.self.self)
	}
	fmt.Println(kept[0].n, kept[1].n, kept[2].n)
}
