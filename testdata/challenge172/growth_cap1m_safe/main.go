// growth_cap1m_safe: as growth_plain_safe with buffers that grow to just below, to
// and past 1 MiB between short ones.
package main

import (
	"fmt"
	"strings"
)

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
		fmt.Println(len(buf), tally(buf))
	}
}

func main() {
	run([][]string{{"abc"}, {strings.Repeat("b", 1<<20)}, {"de"}, {strings.Repeat("c", 1<<20), "d"}, {"x", "yz"}, {strings.Repeat("e", 1<<20-1)}, {"f"}})
}
