package main

import "fmt"

type base struct{ n int }

func (b *base) take(p []rec) { b.n += len(p) }

// meter has no take of its own here: m.take is base.take.
type meter struct{ base }

func run(m *meter, sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]rec, n)
		load(items, i)
		m.take(items)
		total = total*3 + weigh(items)
	}
	return total
}

func main() {
	m := &meter{}
	fmt.Println(run(m, []int{5, 3, 4, 5}), m.n)
}
