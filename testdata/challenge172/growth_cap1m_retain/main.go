// growth_cap1m_retain: as growth_cap1m_safe, but the first buffer, which stays below
// 1 MiB, is read after the loop.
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
	var kept []byte
	for i, row := range rows {
		var buf []byte
		for _, w := range row {
			buf = append(buf, w...)
		}
		if i == 0 {
			kept = buf
		}
		fmt.Println(len(buf), tally(buf))
	}
	fmt.Println(len(kept), tally(kept))
}

func main() {
	run([][]string{{strings.Repeat("a", 1<<19)}, {strings.Repeat("b", 1<<19)}, {"de"}, {strings.Repeat("c", 1<<20), "d"}})
}
