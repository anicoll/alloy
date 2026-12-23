// typed_fieldback_retain: the slice field of the first record outlives it. The
// record may be reused, the backing array of the field may not.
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

func addTags(p *page, n int) {
	for j := 0; j < n; j++ {
		p.tags = append(p.tags, string(rune('a'+p.id))+"-tag")
	}
}

func readTags(p *page) int {
	t := 0
	for _, s := range p.tags {
		t = t*3 + int(s[0])
	}
	return t % 100003
}

func run(sizes []int) int {
	total := 0
	var kids []*rec
	var saved []string
	for i, n := range sizes {
		p := &page{id: i, kid: &rec{n: i}}
		addTags(p, n)
		kids = append(kids, p.kid)
		total += readTags(p)
		if i == 0 {
			saved = p.tags
		}
	}
	for _, k := range kids {
		total = total*10 + k.n
	}
	fmt.Println(saved)
	return total
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 5}))
}
