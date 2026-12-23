// lx_t_bestelement_retain: the address of the largest element of any round is
// kept.
package main

import "fmt"

type rec struct {
	name string
	n    int
}

func main() {
	best := &rec{}
	for i, sz := range []int{4, 3, 4} {
		items := make([]rec, sz)
		for j := range items {
			items[j].name = fmt.Sprint(i, ".", j)
			items[j].n = (i*7 + j*5) % 11
			if items[j].n > best.n {
				best = &items[j]
			}
		}
	}
	fmt.Println(best.name, best.n)
}
