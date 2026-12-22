// nx_t_elements_head: the first element stores its own address in a list it points to.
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
	if items[0].out.head == nil {
		items[0].out.head = &items[0]
	}
}

func run(sizes []int) {
	l := &list{}
	for i, n := range sizes {
		items := make([]rec, n)
		for j := range items {
			items[j].n = 10*i + j
			items[j].out = l
		}
		link(items)
	}
	for p := l.head; p != nil; p = p.next {
		fmt.Println(p.n)
	}
}

func main() { run([]int{3, 3, 1}) }
