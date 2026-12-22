// growth_overlap_safe: the buffer is appended to itself and a middle element
// is removed by an overlapping append.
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
		buf = append(buf, row[0]...)
		buf = append(buf, buf...)
		buf = append(buf[:1], buf[2:]...)
		fmt.Println(string(buf))
	}
}

func main() {
	run([][]string{{"abcd", "the first long tail of exactly 40 bytes..."}, {"efgh", "the second long tail, just as long as it"}, {"ijkl", "the first long tail of exactly 40 bytes..."}})
}
