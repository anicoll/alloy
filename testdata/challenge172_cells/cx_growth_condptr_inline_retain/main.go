// cx_growth_condptr_inline_retain: the pointer starts at a local and is moved to the
// long-lived cell in round 0.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var reg struct {
	hits int
	v    []byte
}

func run(rows [][]string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		var tmp []byte
		d := &tmp
		if i == 0 {
			d = &reg.v
		}
		*d = buf
		total += tally(*d)
	}
	return total*100000 + tally(reg.v)
}

func main() {
	fmt.Println(run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}}))
}
