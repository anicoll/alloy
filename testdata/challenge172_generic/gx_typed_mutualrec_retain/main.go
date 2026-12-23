// gx_typed_mutualrec_retain: mutually recursive generics swap an array and a slice argument.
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

type view interface{ [2]rec | []rec }

func even[A, B view](depth int, sizes []int, emit func(any)) {
	var out []A
	for i, n := range sizes {
		items := make([]rec, n)
		load(items, i)
		out = append(out, A(items))
	}
	for _, v := range out {
		emit(v)
	}
	if depth > 0 {
		odd[A, B](depth-1, sizes, emit)
	}
}

func odd[A, B view](depth int, sizes []int, emit func(any)) { even[B, A](depth, sizes, emit) }

func main() {
	even[[2]rec, []rec](1, []int{5, 3, 4}, func(v any) {
		switch v := v.(type) {
		case [2]rec:
			fmt.Println("array", weigh(v[:]))
		case []rec:
			fmt.Println("slice", weigh(v))
		}
	})
}
