// lx_t_global_retain: the slice of records of every round is stored in a
// package variable.
package main

import "fmt"

type rec struct {
	name string
	n    int
}

var pages [][]rec

func main() {
	for i, n := range []int{2, 3, 2} {
		items := make([]rec, n)
		for j := range items {
			items[j] = rec{fmt.Sprint(i, "/", j), i * j}
		}
		pages = append(pages, items)
	}
	fmt.Println(pages)
}
