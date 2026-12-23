// cx_growth_viewsum_retain: a view of the buffer goes to a callee that keeps it in round 0.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var kept []byte

func note(v []byte, i int) int {
	if i == 0 {
		kept = v
	}
	return tally(v)
}

func count(v []byte, i int) int { return tally(v) + i }

func run(rows [][]string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		total += note(buf[1:], i)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}}))
}
