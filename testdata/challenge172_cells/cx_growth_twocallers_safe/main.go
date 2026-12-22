// cx_growth_twocallers_safe: as the retain twin, but every possible destination is a
// local that dies in the same round.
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

func put(d *[]byte, v []byte) { *d = v }

func near(v []byte) int {
	var tmp []byte
	put(&tmp, v)
	return tally(tmp)
}

func run(rows [][]string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		var spare []byte
		total += near(buf)
		if i == 0 {
			put(&spare, buf)
		}
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}}))
}
