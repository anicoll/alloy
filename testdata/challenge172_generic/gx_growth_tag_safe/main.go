// gx_growth_tag_safe: a generic function whose type parameter has nothing to do with the grown buffer.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var rows = [][]string{{"alpha", "beta", "gamma-gamma"}, {"one", "two"}, {"xyz", "xyz", "xyz"}}

type group[K comparable] struct {
	key  K
	rows [][]string
}

func (g group[K]) Total(want K) int {
	total := 0
	for _, row := range g.rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		if g.key == want {
			total = total*3 + tally(buf)
		}
	}
	return total
}

type totaller interface{ Total(want string) int }

func main() {
	fmt.Println(group[int]{4, rows}.Total(4))
	var t totaller = group[string]{"k", rows}
	fmt.Println(t.Total("k"))
}
