// cx_growth_switchsel_safe: as the retain twin, but every possible destination is a local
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

// stash stores v and reports its contents.
func stash(v []byte, i int, far *[]byte) int {
	total := 0
	var tmp, spare []byte
	var d *[]byte
	switch i {
	case 1:
		fallthrough
	case 2:
		d = &tmp
	case 0:
		d = &spare
	default:
		d = &tmp
	}
	*d = v
	total += tally(*d)
	return total
}

func run(rows [][]string, out *[]byte) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		total += stash(buf, i, out)
	}
	return total
}

func main() {
	var kept []byte
	fmt.Println(run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}}, &kept))
	fmt.Println(tally(kept))
}
