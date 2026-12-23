// cx_growth_closurevar_retain: a closure that shares d redirects it; the closure never
// sees the buffer.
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
	far := func() { d = &kept }
	if i == 0 {
		far()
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
