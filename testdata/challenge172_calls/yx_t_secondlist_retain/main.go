// yx_t_secondlist_retain: link puts the record on a list of this round and then on one that outlives the loop.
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
			link(it, &lasting)
		}
	}
	return total, lasting
}

func main() {
	total, l := run([]string{"ann", "bo", "cyd", "dora"})
	fmt.Println(total)
	for ; l != nil; l = l.next {
		fmt.Println(l.name)
	}
}
