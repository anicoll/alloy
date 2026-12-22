// nx_t_partial_load: n is shadowed by a smaller number, so later elements are never written.
package main

import "fmt"

type rec struct {
	n    int
	name *string
}

func run(sizes []int) {
	names := []string{"a", "b", "c"}
	for i, n := range sizes {
		items := make([]rec, n)
		n := n - i
		for j := range n {
			items[j].name = &names[i]
			items[j].n = j
		}
		set := 0
		for j := range items {
			if items[j].name != nil {
				set++
			}
		}
		fmt.Println(n, set)
	}
}

func main() { run([]int{4, 4, 4}) }
