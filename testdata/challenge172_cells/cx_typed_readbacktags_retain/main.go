// cx_typed_readbacktags_retain: the value is read back through a pointer to one of two
// locals and that result is stored in the long-lived cell.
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

// stash stores v and reports its contents.
func stash(v []string, i int) int {
	total := 0
	tmp := v
	var none []string
	d := &none
	if i < 3 {
		d = &tmp
	}
	if i == 0 {
		to := &kept
		*to = *d
	}
	total += tally(*d)
	return total
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		p := &page{id: i}
		for j := 0; j < n; j++ {
			p.tags = append(p.tags, names[(3*i+j)%len(names)])
		}
		total += p.id
		total += stash(p.tags, i)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{5, 3, 7, 5}))
}
