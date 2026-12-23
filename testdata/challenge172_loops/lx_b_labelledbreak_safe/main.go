// lx_b_labelledbreak_safe: a labelled break inside a switch leaves the outer
// loop, and nothing reads the buffer after it.
package main

import "fmt"

func find(rows []string, want byte) (row, col int) {
scan:
	for i, r := range rows {
		b := make([]byte, len(r))
		copy(b, r)
		for j := range b {
			switch b[j] {
			case want:
				row, col = i, j
				break scan
			case '.':
				continue scan
			}
		}
	}
	return
}

func main() { fmt.Println(find([]string{"ab.x", "cdx", "xe"}, 'x')) }
