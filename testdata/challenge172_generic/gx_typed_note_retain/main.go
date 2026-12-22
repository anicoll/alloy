// gx_typed_note_retain: the type argument decides whether a record is stored by value or by address.
package main

import "fmt"

type rec struct {
	name string
	next *rec
	n    int
}

var anchor = &rec{name: "anchor", n: 1}

// load fills every record. Only round 0 links the anchor.
func load(items []rec, round int) {
	for j := range items {
		items[j].name = "item"
		items[j].n = 10*round + j
		if round == 0 {
			items[j].next = anchor
		}
	}
}

func weigh(items []rec) int {
	t := 0
	for j := range items {
		t = t*3 + len(items[j].name) + items[j].n
		if items[j].next != nil {
			t += 1000 * items[j].next.n
		}
	}
	return t
}

type cell interface{ rec | *rec }

func note[T cell](dst *[]T, one func(*rec) T, items []rec) {
	*dst = append(*dst, one(&items[len(items)-1]))
}

type log[T cell] struct {
	one func(*rec) T
	out []T
}

func (l *log[T]) Run(sizes []int) {
	for i, n := range sizes {
		items := make([]rec, n)
		load(items, i)
		note(&l.out, l.one, items)
	}
}

type runner interface{ Run(sizes []int) }

func main() {
	v := &log[rec]{one: func(r *rec) rec { return *r }}
	v.Run([]int{4, 4, 4})
	for _, r := range v.out {
		fmt.Println(r.n, r.next != nil)
	}
	p := &log[*rec]{one: func(r *rec) *rec { return r }}
	var x runner = p
	x.Run([]int{4, 4, 4})
	for _, r := range p.out {
		fmt.Println(r.n, r.next != nil)
	}
}
