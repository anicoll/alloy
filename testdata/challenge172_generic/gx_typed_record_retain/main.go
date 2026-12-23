// gx_typed_record_retain: one record per iteration, kept by one instance as a pointer.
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

type taker interface{ take(r *rec) }

type sum struct{ n int }

func (s *sum) take(r *rec) { s.n = s.n*3 + r.n }

type stack struct{ top *rec }

func (s *stack) take(r *rec) { r.next = s.top; s.top = r }

type base[K taker] struct{ sink K }

func (b base[K]) Run(rounds int) {
	for i := range rounds {
		r := &rec{name: "r"}
		r.n = 10 * (i + 1)
		b.sink.take(r)
	}
}

type job struct{ base[*stack] }

type runner interface{ Run(rounds int) }

func main() {
	s := &sum{}
	base[*sum]{s}.Run(3)
	fmt.Println(s.n)
	st := &stack{}
	var r runner = job{base[*stack]{st}}
	r.Run(3)
	for i, p := 0, st.top; p != nil && i < 5; i, p = i+1, p.next {
		fmt.Println(p.name, p.n)
	}
}
