// growth_alias9_retain: the ninth call-result alias of a grown buffer is kept.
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

var kept []byte

// clip drops the last byte, so every call result is a different header on the
// same storage.
func clip(b []byte) []byte { return b[:len(b)-1] }

func follow(b []byte) int {
	a1 := clip(b)
	a2 := clip(a1)
	a3 := clip(a2)
	a4 := clip(a3)
	a5 := clip(a4)
	a6 := clip(a5)
	a7 := clip(a6)
	a8 := clip(a7)
	a9 := clip(a8)
	if kept == nil {
		kept = a9
	}
	return tally(a9)
}

func run(rows [][]string) {
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		follow(buf)
		fmt.Println(len(buf))
	}
	fmt.Println(string(kept))
}

func main() {
	run([][]string{{"abcd", "the first long tail of exactly 40 bytes..."}, {"efgh", "the second long tail, just as long as it"}, {"ijkl", "the first long tail of exactly 40 bytes..."}})
}
