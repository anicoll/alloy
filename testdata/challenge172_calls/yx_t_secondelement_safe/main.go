// yx_t_secondelement_safe: the second call is only read in the round.
package main

import "fmt"

type cell struct {
	n    int
	peer *cell
}

func pick(cs []cell, i int) *cell { return &cs[i] }

func run(rounds int) (int, []*cell) {
	total := 0
	var out []*cell
	for r := range rounds {
		cs := make([]cell, 3)
		for i := range cs {
			cs[i].n = 10*r + i
		}
		cs[0].peer = pick(cs, 1)
		total += cs[0].peer.n
		out = append(out, &cell{n: pick(cs, 2).n})
	}
	return total, out
}

func main() {
	total, out := run(3)
	fmt.Println(total)
	for _, c := range out {
		fmt.Println(c.n)
	}
}
