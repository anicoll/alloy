// gx_typed_reader_retain: the keeping type argument is reached only through a function value in a map.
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

type reader interface{ read(items []rec) }

type sum struct{ n int }

func (s *sum) read(items []rec) { s.n = s.n*5 + weigh(items) }

func feed[R reader](r R, sizes []int) {
	for i, n := range sizes {
		items := make([]rec, n)
		r.read(items)
		load(items, i)
		r.read(items)
	}
}

type hold struct{ all [][]rec }

func (h *hold) read(items []rec) { h.all = append(h.all, items) }

func main() {
	s := &sum{}
	feed(s, []int{5, 3, 4})
	fmt.Println(s.n)
	h := &hold{}
	fs := map[string]func(*hold, []int){"hold": feed[*hold]}
	fs["hold"](h, []int{5, 3, 4})
	for _, items := range h.all {
		fmt.Println(weigh(items))
	}
}
