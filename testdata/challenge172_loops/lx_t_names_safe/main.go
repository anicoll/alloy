// lx_t_names_safe: a slice of records with a string field, read before it is
// written and dead at the end of the round.
package main

import "fmt"

type rec struct {
	name string
	n    int
}

func main() {
	words := []string{"pear", "fig", "apple", "kiwi", "plum"}
	t := 0
	for i, n := range []int{5, 2, 4, 5} {
		items := make([]rec, n)
		for j := range items {
			t = t*3 + len(items[j].name) + items[j].n
			if j%2 == i%2 {
				items[j].name = words[j]
				items[j].n = i + 1
			}
		}
		for j := range items {
			t += len(items[j].name) * items[j].n
		}
	}
	fmt.Println(t)
}
