// growth_stale_retain: a reslice past the length exposes bytes up to the
// capacity, which are zero for storage fresh from append.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(rows [][]string) {
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		fmt.Println(buf[:4])
	}
}

func main() {
	run([][]string{{"abcd"}, {"x"}})
}
