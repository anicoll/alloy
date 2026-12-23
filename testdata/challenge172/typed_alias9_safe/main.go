// typed_alias9_safe: as typed_alias9_retain, but the ninth alias is copied.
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

var kept []rec

func trim(r []rec) []rec { return r[:len(r)-1] }

func follow(r []rec) {
	a1 := trim(r)
	a2 := trim(a1)
	a3 := trim(a2)
	a4 := trim(a3)
	a5 := trim(a4)
	a6 := trim(a5)
	a7 := trim(a6)
	a8 := trim(a7)
	a9 := trim(a8)
	if kept == nil {
		kept = append([]rec(nil), a9...)
	}
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		load(items, i)
		follow(items)
		total += weigh(items)
	}
	total = total*1000 + weigh(kept)
	return total
}

func main() {
	fmt.Println(run([]int{12, 11, 14, 12}))
}
