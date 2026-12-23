// gx_typed_element_retain: the type argument selects a record by value or by address.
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

func pick[T rec | *rec](items []rec) (v T) {
	switch p := any(&v).(type) {
	case *rec:
		*p = items[0]
	case **rec:
		*p = &items[0]
	}
	return v
}

type heads[T rec | *rec] struct{ out []T }

func (h *heads[T]) run(sizes []int) {
	for i, n := range sizes {
		items := make([]rec, n)
		load(items, i)
		h.out = append(h.out, pick[T](items))
	}
}

func main() {
	v := &heads[rec]{}
	v.run([]int{5, 3, 4})
	for _, r := range v.out {
		fmt.Println(r.name, r.n, r.next != nil)
	}
	p := &heads[*rec]{}
	run := p.run
	run([]int{5, 3, 4})
	for _, r := range p.out {
		fmt.Println(r.name, r.n, r.next != nil)
	}
}
