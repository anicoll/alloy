// cx_typed_gencell_retain: a generic type holds the destination; one method moves it,
// another stores through it.
package main

import "fmt"

type rec struct {
	n   int
	kid *rec
}

var shared = &rec{n: 1}

func tally(r *rec) int {
	if r == nil {
		return 0
	}
	if r.kid != nil {
		return r.n + 1000*r.kid.n
	}
	return r.n
}

type slot[T any] struct{ at *T }

func (s *slot[T]) aim(p *T) { s.at = p }

func (s slot[T]) put(v T) { *s.at = v }

func run(sizes []int) int {
	total := 0
	kept := new(*rec)
	for i, n := range sizes {
		r := &rec{n: n + i}
		if i == 0 {
			r.kid = shared
		}
		var tmp *rec
		s := slot[*rec]{at: &tmp}
		if i == 0 {
			s.aim(kept)
		}
		s.put(r)
		total += tally(*s.at)
	}
	return total*100000 + tally(*kept)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 6}))
}
