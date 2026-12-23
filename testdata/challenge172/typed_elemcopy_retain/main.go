// typed_elemcopy_retain: the first element is copied by value; the copy shares
// the backing array of its slice field.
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
	var snap page
	for i, n := range sizes {
		pages := make([]page, n)
		for j := range pages {
			pages[j].tags = append(pages[j].tags, names[(3*i+j)%len(names)])
			total += len(pages[j].tags) + len(pages[j].tags[0])
		}
		if i == 0 {
			snap = pages[0]
		}
	}
	fmt.Println(snap.tags)
	return total
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 5}))
}
