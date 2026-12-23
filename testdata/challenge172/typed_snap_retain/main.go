// typed_snap_retain: the first record is copied by value; the copy shares the
// backing array of the slice field.
package main

import "fmt"

type rec struct {
	name string
	kid  *rec
	n    int
}

var shared = &rec{name: "shared", n: 1}

// load fills every element; only the first round links kids.
func load(items []rec, round int) {
	for j := range items {
		items[j].name = "item"
		items[j].n = 10*round + j
		if round == 0 {
			items[j].kid = shared
		}
	}
}

func weigh(items []rec) int {
	t := 0
	for j := range items {
		t += len(items[j].name) + items[j].n
		if items[j].kid != nil {
			t += 1000 * items[j].kid.n
		}
	}
	return t
}

type page struct {
	id   int
	kid  *rec
	tags []string
}

var names = []string{"red", "green", "blue", "grey", "black", "white", "pink", "teal"}

func run(sizes []int) int {
	total := 0
	var kids []*rec
	var snap page
	for i, n := range sizes {
		p := &page{id: i, kid: &rec{n: i}}
		for j := 0; j < n; j++ {
			p.tags = append(p.tags, names[(3*i+j)%len(names)])
		}
		kids = append(kids, p.kid)
		total += len(p.tags) + len(p.tags[0])
		if i == 0 {
			snap = *p
		}
	}
	for _, k := range kids {
		total = total*10 + k.n
	}
	fmt.Println(snap.tags)
	return total
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 5}))
}
