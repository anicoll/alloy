// lx_t_arrayfieldslice_retain: slicing an array field gives a view of the
// record itself.
package main

import "fmt"

type block struct {
	label *string
	data  [6]byte
}

func main() {
	var views [][]byte
	for _, w := range []string{"abcdef", "ghijkl", "mnopqr"} {
		b := new(block)
		b.label = &w
		copy(b.data[:], w)
		views = append(views, b.data[1:4])
	}
	fmt.Printf("%s\n", views)
}
