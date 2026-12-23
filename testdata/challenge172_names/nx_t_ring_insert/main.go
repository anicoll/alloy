// nx_t_ring_insert: the record joins a circular list whose head is outside the loop.
package main

import "fmt"

type rec struct {
	n          int
	next, prev *rec
}

func link(r, head *rec) {
	r.next = head
	r.prev = head.prev
	r.prev.next = r
	r.next.prev = r
}

func run() {
	head := &rec{n: -1}
	head.next, head.prev = head, head
	for i := range 3 {
		r := &rec{}
		r.n = i
		link(r, head)
	}
	n := 0
	for r := head.next; r != head && n < 9; r = r.next {
		fmt.Println(r.n)
		n++
	}
}

func main() { run() }
