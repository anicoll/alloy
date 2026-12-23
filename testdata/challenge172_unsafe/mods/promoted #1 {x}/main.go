package main

import "fmt"

type base struct{ n int }

func (b *base) take(p []byte) { b.n += len(p) }

// meter has no take of its own here: m.take is base.take.
type meter struct{ base }

func run(m *meter, sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('n'+i))
		fill(b, byte('a'+i))
		m.take(b)
		total = total*3 + tally(a) - tally(b)
	}
	return total
}

func main() {
	m := &meter{}
	fmt.Println(run(m, []int{48, 40, 33, 48}), m.n)
}
