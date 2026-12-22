// cx_growth_loadback_retain: the store that keeps the value takes it from a load through
// a pointer to one of two locals.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

// stash stores v and reports its contents.
func stash(v []byte, i int, far *[]byte) int {
	total := 0
	var tmp, none []byte
	tmp = v
	q := &none
	if i < 2 {
		q = &tmp
	}
	if i == 0 {
		d := far
		*d = *q
	}
	total += tally(tmp)
	return total
}

func run(rows [][]string) int {
	total := 0
	var kept []byte
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		total += stash(buf, i, &kept)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}}))
}
