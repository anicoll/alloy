// lx_t_compare_safe: only copies of comparable records leave the round, and ==
// compares them field by field.
package main

import "fmt"

type point struct {
	name string
	x, y int
}

func main() {
	var last point
	same := 0
	for _, n := range []int{2, 3, 2, 2} {
		ps := make([]point, n)
		for j := range ps {
			ps[j] = point{"p", n, j}
		}
		if ps[0] == last {
			same++
		}
		last = ps[0]
	}
	fmt.Println(same, last)
}
