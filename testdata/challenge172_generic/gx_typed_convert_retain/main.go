// gx_typed_convert_retain: converting to a slice shares the records, converting to an array copies them.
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

// pairs keeps T(items): an array conversion copies the records, a slice
// conversion shares them.
type pairs[T ~[2]rec | ~[]rec] struct{ out []T }

func (p *pairs[T]) Run(sizes []int) {
	for i, n := range sizes {
		items := make([]rec, n)
		load(items, i)
		p.out = append(p.out, T(items))
	}
}

type runner interface{ Run(sizes []int) }

func main() {
	a := &pairs[[2]rec]{}
	a.Run([]int{5, 3, 4})
	for _, v := range a.out {
		fmt.Println(weigh(v[:]))
	}
	s := &pairs[[]rec]{}
	var r runner = s
	r.Run([]int{5, 3, 4})
	for _, v := range s.out {
		fmt.Println(weigh(v))
	}
}
