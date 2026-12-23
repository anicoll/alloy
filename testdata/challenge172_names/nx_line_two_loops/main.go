// nx_line_two_loops: two loops claim the same source position; the second keeps its buffers.
package main

import "fmt"

func run(sizes []int) (kept [][]byte) {
	for i, n := range sizes {
//line same.tmpl:40:1
		buf := make([]byte, n)
		fill(buf, byte('a'+i))
		fmt.Println(show(buf))
	}
	for i, n := range sizes {
//line same.tmpl:40:1
		buf := make([]byte, n)
		fill(buf, byte('p'+i))
		kept = append(kept, buf)
	}
	return kept
}

func main() {
	for _, b := range run([]int{4, 4, 3}) {
		fmt.Println(show(b))
	}
}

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
