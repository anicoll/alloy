// nx_r_line_same_statement: a block directive gives both buffers of one iteration the same position; only the second is kept.
package main

import "fmt"

func run(sizes []int) {
	var kept [][]byte
	for i, n := range sizes {
		a := /*line r.y:3:3*/ make([]byte, n)
		b := /*line r.y:3:3*/ make([]byte, n)
		fill(a, byte('a'+i))
		copy(b, a)
		kept = append(kept, b)
	}
	for _, b := range kept {
		fmt.Println(show(b))
	}
}

func main() { run([]int{4, 4, 2}) }

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

// show renders a zero byte as a dot.
func show(b []byte) string {
	s := ""
	for _, c := range b {
		if c == 0 {
			s += "."
		} else {
			s += string(rune(c))
		}
	}
	return s
}
