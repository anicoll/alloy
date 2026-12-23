// cx_growth_receiver_safe: as the retain twin, but every possible destination is a local
// that dies in the same round.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type box struct{ v []byte }

func (x *box) set(v []byte) { x.v = v }

var root box

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	var l, spare box
	x := &l
	if i == 0 {
		x = &spare
	}
	x.set(v)
	total += tally(x.v)
	return total
}

func run(rows [][]string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		total += stash(buf, i)
	}
	return total*100000 + tally(root.v)
}

func main() {
	fmt.Println(run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}}))
}
