// yx_t_secondelement_retain: pick gives the address of an element; the one of the second call outlives the round.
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
		out = append(out, pick(cs, 2))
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
