// yx_t_secondlist_safe: the list that outlives the loop gets a record of its own.
package main

import "fmt"

type item struct {
	name string
	next *item
	hits []int
}

func link(it *item, list **item) {
	it.next = *list
	*list = it
}

func run(names []string) (int, *item) {
	total := 0
	var lasting *item
	for i, n := range names {
		it := &item{name: n}
		var short *item
		link(it, &short)
		total += len(short.name)
		if i%2 == 1 {
			link(&item{name: it.name}, &lasting)
		}
	}
	return total, lasting
}

func main() {
	total, l := run([]string{"ann", "bo", "cyd", "dora"})
	fmt.Println(total)
	for n := 0; l != nil && n < 9; n, l = n+1, l.next { // a wrong reuse makes the list a ring
		fmt.Println(l.name)
	}
}
