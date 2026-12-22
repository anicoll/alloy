// cx_typed_retvaluetags_safe: as the retain twin, but every possible destination is a
// local that dies in the same round.
package main

import "fmt"

type page struct {
	id   int
	kid  *page
	tags []string
}

var names = []string{"red", "green", "blue", "grey", "black", "white", "pink", "teal"}

func tally(tags []string) int {
	t := 0
	for _, s := range tags {
		t = t*3 + int(s[0]) + len(s)
	}
	return t % 99991
}

var kept []string

// pass returns v by way of a pointer to one of two locals.
func pass(v []string, i int) []string {
	tmp := v
	var none []string
	d := &none
	if i < 3 {
		d = &tmp
	}
	return *d
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		p := &page{id: i}
		for j := 0; j < n; j++ {
			p.tags = append(p.tags, names[(3*i+j)%len(names)])
		}
		total += p.id
		w := pass(p.tags, i)
		if i == 0 {
			total += len(w)
		}
		total += tally(w)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 5}))
}
