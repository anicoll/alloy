// growth_calleecap_retain: a callee observes the capacity.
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

func roomy(b []byte) bool { return cap(b) > 16 }

func run(rows [][]string) {
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		fmt.Println(roomy(buf))
	}
}

func main() {
	run([][]string{{"abcd", "the first long tail of exactly 40 bytes..."}, {"efgh", "the second long tail, just as long as it"}, {"ijkl", "the first long tail of exactly 40 bytes..."}, {"x"}})
}
