// lx_t_emptyslice_safe: a zero-length slice of records is not nil and has no
// capacity.
package main

import "fmt"

func main() {
	for _, n := range []int{3, 0, 2, 0} {
		names := make([]string, n)
		for j := range names {
			names[j] = "x"
		}
		fmt.Println(names == nil, len(names), cap(names))
	}
}
