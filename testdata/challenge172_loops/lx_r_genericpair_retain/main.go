// lx_r_genericpair_retain: a generic pair is built from both buffers and
// collected.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type pair[A, B any] struct {
	a A
	b B
}

func mk[A, B any](a A, b B) *pair[A, B] { return &pair[A, B]{a, b} }

func main() {
	var ps []*pair[int, []byte]
	for i, n := range []int{3, 2, 3} {
		x := make([]byte, n)
		y := make([]byte, n)
		fill(x, byte(i))
		fill(y, byte('a'+5*i))
		first := mk(x, len(y))
		ps = append(ps, mk(len(first.a), y))
	}
	for _, p := range ps {
		fmt.Print(p.a, string(p.b), " ")
	}
	fmt.Println()
}
