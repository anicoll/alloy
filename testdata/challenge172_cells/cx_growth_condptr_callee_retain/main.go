// cx_growth_condptr_callee_retain: the pointer starts at a local and is moved to the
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

var kept []byte

// stash stores v and reports its contents.
func stash(v []byte, i int) int {
	total := 0
	var tmp []byte
	d := &tmp
	if i == 0 {
		d = &kept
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
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}}))
}
