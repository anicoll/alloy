// cx_typed_copydst_retain: copy writes the header into a slice that may be local or long-lived.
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

var shelf [1][]rec

// stash stores v and reports its contents.
func stash(v []rec, i int) int {
	total := 0
	var loc [1][]rec
	d := loc[:]
	if i == 0 {
		d = shelf[:]
	}
	copy(d, [][]rec{v})
	total += tally(d[0])
	return total
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		total += 7 * tally(items)
		load(items, i)
		total += stash(items, i)
	}
	return total*100000 + tally(shelf[0])
}

func main() {
	fmt.Println(run([]int{5, 3, 4, 5}))
}
