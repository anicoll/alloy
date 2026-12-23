// cx_typed_retload_retain: the caller loads the buffer from a returned pointer into a
// variable declared outside the loop.
package main

import "fmt"

type rec struct {
	n   int
	kid *rec
}

var shared = &rec{n: 1}

// load fills every record; only the first round links kids.
func load(items []rec, round int) {
	for j := range items {
		items[j].n = 10*round + j + 1
		if round == 0 {
			items[j].kid = shared
		}
	}
}

func tally(items []rec) int {
	t := 0
	for j := range items {
		t += items[j].n
		if items[j].kid != nil {
			t += 1000 * items[j].kid.n
		}
	}
	return t
}

// pick returns the address of the local that holds v.
func pick(v []rec, i int) *[]rec {
	tmp := v
	var none []rec
	d := &none
	if i < 3 {
		d = &tmp
	}
	return d
}

func run(sizes []int) int {
	total := 0
	var got []rec
	for i, n := range sizes {
		items := make([]rec, n)
		total += 7 * tally(items)
		load(items, i)
		if i == 0 {
			got = *pick(items, i)
		}
		total += tally(got)
	}
	return total*100000 + tally(got)
}

func main() {
	fmt.Println(run([]int{5, 3, 4, 5}))
}
