// nx_t_elements_linked_safe: elements of one slice are linked to each other; last round has fewer, unlinked elements.
package main

import "fmt"

type rec struct {
	n    int
	next *rec
	out  *list
}

type list struct{ head *rec }

func link(items []rec) {
	for j := 1; j < len(items); j++ {
		items[j-1].next = &items[j]
	}
}

func run(sizes []int) {
	for i, n := range sizes {
		items := make([]rec, n)
		fmt.Println(items[0].n, items[0].next == nil)
		for j := range items {
			items[j].n = 10*i + j
		}
		link(items)
		t := 0
		for p := &items[0]; p != nil; p = p.next {
			t += p.n
		}
		fmt.Println(t)
	}
}

func main() { run([]int{3, 3, 1}) }
