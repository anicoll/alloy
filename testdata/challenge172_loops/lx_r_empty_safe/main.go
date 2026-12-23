// lx_r_empty_safe: a zero-length member is not nil and has no capacity to
// spill into its neighbour.
package main

import "fmt"

func main() {
	for _, n := range []int{0, 2, 0} {
		a := make([]byte, n)
		b := make([]byte, 2)
		b[0], b[1] = 'x', 'y'
		fmt.Println(a == nil, len(a), cap(a), cap(b), string(b))
	}
}
