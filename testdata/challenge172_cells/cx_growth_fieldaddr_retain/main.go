// cx_growth_fieldaddr_retain: the pointer is the address of a field of a local or of a
// package-level struct.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type box struct {
	hits int
	v    []byte
}

var root box

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	var l box
	d := &l.v
	if i == 0 {
		d = &root.v
	}
	*d = v
	total += tally(*d)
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
