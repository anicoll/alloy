// gx_typed_genericrec_safe: a generic record type, no instance keeps it.
package main

import "fmt"

type entry[K any] struct {
	key  K
	data *int
	pos  int
}

var one = 1

func scan[K any](k K, sizes []int) int {
	total := 0
	for i, n := range sizes {
		page := make([]entry[K], n)
		if page[0].data != nil {
			total += 100000
		}
		for j := range page {
			page[j] = entry[K]{k, &one, 10*i + j}
		}
		total = total*3 + page[0].pos + *page[0].data
	}
	return total
}

func main() {
	fmt.Println(scan(4, []int{5, 3, 4}))
	fmt.Println(scan("k", []int{5, 3, 4}))
}
