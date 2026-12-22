// cx_growth_recstore_retain: the value travels down a recursion that swaps the
// destinations on every level.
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

// deep swaps its destinations on every level and stores v at the end.
func deep(d, alt *[]byte, v []byte, k int) {
	if k == 0 {
		*d = v
		return
	}
	deep(alt, d, v, k-1)
}

func run(rows [][]string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		var tmp []byte
		deep(&tmp, &kept, buf, 1+min(i, 1))
		total += tally(buf)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}}))
}
