// lx_t_fieldpointer_retain: only the address of an int field is kept, which
// keeps the record.
package main

import "fmt"

type rec struct {
	name string
	n    int
}

func main() {
	var ps []*int
	for i, w := range []string{"a", "bb", "ccc"} {
		r := &rec{name: w}
		r.n = len(r.name) * (i + 1)
		ps = append(ps, &r.n)
	}
	*ps[0] += 100
	fmt.Println(*ps[0], *ps[1], *ps[2])
}
