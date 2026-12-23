// lx_t_innermap_safe: the outer slice may be reused, but each map is made in
// its round and one per round is kept.
package main

import "fmt"

type group struct {
	name string
	m    map[string]int
}

func main() {
	var kept []map[string]int
	for i, n := range []int{2, 3, 2} {
		gs := make([]group, n)
		for j := range gs {
			if gs[j].m == nil {
				gs[j].m = make(map[string]int)
			}
			gs[j].m["n"] += 10*i + j
		}
		kept = append(kept, gs[1].m)
	}
	fmt.Println(kept)
}
