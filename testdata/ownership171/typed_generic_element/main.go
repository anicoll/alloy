// The size of an element depends on the type argument, and with it the number of
// elements that may be kept.
package main

import "fmt"

type entry[K comparable] struct {
	key  K
	next *int
}

func count[K comparable](keys []K) (n int) {
	for range 3 {
		es := make([]entry[K], len(keys))
		for i, k := range keys {
			es[i].key = k
		}
		n += len(es)
	}
	return n
}

type page[K comparable] struct {
	id   int
	all  []entry[K]
	next *int
}

func fill[K comparable](p *page[K], keys []K) { p.id = len(keys) }

func sizes[K comparable](keys []K) (n int) {
	for range 3 {
		var p page[K]
		fill(&p, keys)
		n += p.id + len(p.all)
	}
	return n
}

func main() {
	fmt.Println(count([]string{"a", "b"}), count([]int{1}), sizes([]string{"a"}), sizes([]int{1, 2}))
}
