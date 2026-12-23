// lx_t_innerslice_safe: the outer slice may be reused, but the inner slices
// are fresh in every round and are kept.
package main

import "fmt"

type rec struct {
	name string
	vals []int
}

func main() {
	var kept [][]int
	for i, n := range []int{2, 2, 2} {
		items := make([]rec, n)
		for j := range items {
			for k := range 3 {
				items[j].vals = append(items[j].vals, 100*i+10*j+k)
			}
		}
		kept = append(kept, items[1].vals)
	}
	fmt.Println(kept)
}
