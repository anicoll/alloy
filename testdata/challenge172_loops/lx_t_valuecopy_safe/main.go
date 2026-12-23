// lx_t_valuecopy_safe: slices.MaxFunc returns a copy of the element, and its
// string is immutable.
package main

import (
	"fmt"
	"slices"
)

type rec struct {
	name string
	n    int
}

func main() {
	var tops []rec
	for i, n := range []int{3, 4, 2} {
		items := make([]rec, n)
		for j := range items {
			items[j] = rec{fmt.Sprint(i, "-", j), (j*5 + i) % 7}
		}
		tops = append(tops, slices.MaxFunc(items, func(a, b rec) int { return a.n - b.n }))
	}
	fmt.Println(tops)
}
