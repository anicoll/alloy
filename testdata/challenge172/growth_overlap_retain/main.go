// growth_overlap_retain: another name for the buffer observes whether the
// overlapping append moved the storage.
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
		buf = append(buf, row[0]...)
		whole := buf
		buf = append(buf, whole...)
		buf[0] = '#'
		fmt.Println(string(whole), string(buf))
	}
}

func main() {
	run([][]string{{"abcd", "the first long tail of exactly 40 bytes..."}, {"efgh", "the second long tail, just as long as it"}, {"ijkl", "the first long tail of exactly 40 bytes..."}})
}
