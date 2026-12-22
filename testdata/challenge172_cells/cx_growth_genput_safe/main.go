// cx_growth_genput_safe: as the retain twin, but every possible destination is a local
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

func choose[T any](c bool, a, b T) T {
	if c {
		return a
	}
	return b
}

func put[T []byte](d *T, v T) int {
	*d = v
	return tally(*d)
}

func run(rows [][]string, out *[]byte) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		var tmp, spare []byte
		total += put(choose(i == 0, &spare, &tmp), buf)
	}
	return total
}

func main() {
	var kept []byte
	fmt.Println(run([][]string{{"abcd", "a tail of thirty two plain bytes"}, {"efgh", "a shorter tail"}, {"ijkl", "another tail of thirty two bytes"}, {"x"}}, &kept))
	fmt.Println(tally(kept))
}
