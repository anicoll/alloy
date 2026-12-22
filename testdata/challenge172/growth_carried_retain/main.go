// growth_carried_retain: a view of the first buffer is carried out of the loop.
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
	var first []byte
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		if i == 0 {
			first = buf[:3]
		}
	}
	fmt.Println(string(first))
}

func main() {
	run([][]string{{"abcd", "the first long tail of exactly 40 bytes..."}, {"efgh", "the second long tail, just as long as it"}, {"ijkl", "the first long tail of exactly 40 bytes..."}})
}
