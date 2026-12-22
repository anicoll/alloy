// growth_oldsub_safe: a view of the short buffer is read before it grows.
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
		old := buf[:2]
		fmt.Println(old[0])
		buf = append(buf, row[1]...)
		buf[0] = '#'
		fmt.Println(tally(buf))
	}
}

func main() {
	run([][]string{{"abcd", "the first long tail of exactly 40 bytes..."}, {"efgh", "the second long tail, just as long as it"}, {"ijkl", "the first long tail of exactly 40 bytes..."}})
}
