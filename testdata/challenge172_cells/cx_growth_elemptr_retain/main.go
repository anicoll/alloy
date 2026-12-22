// cx_growth_elemptr_retain: the address of the first element rests in a local cell, is
// read back through a pointer and is kept.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var first *byte

func peek(p *byte) int {
	if p == nil {
		return 0
	}
	return int(*p)
}

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	tmp := &v[0]
	var none *byte
	d := &none
	if i < 3 {
		d = &tmp
	}
	if i == 0 {
		to := &first
		*to = *d
	}
	total += tally(v)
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
	return total*100000 + peek(first)
}

func main() {
	fmt.Println(run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}}))
}
