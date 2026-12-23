// growth_stale_safe: a reslice within the length.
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
		fmt.Println(buf[0:len(buf)])
	}
}

func main() {
	run([][]string{{"abcd"}, {"x"}})
}
