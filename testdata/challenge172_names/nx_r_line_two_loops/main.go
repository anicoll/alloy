// nx_r_line_two_loops: two loops with two buffers each claim the same two positions; the second loop keeps one.
package main

import "fmt"

func run(sizes []int) (kept [][]byte) {
	for i, n := range sizes {
//line r.y:20:1
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, byte('a'+i))
		copy(b, a)
		fmt.Println(show(a), show(b))
	}
	for i, n := range sizes {
//line r.y:20:1
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, byte('p'+i))
		copy(b, a)
		kept = append(kept, a)
	}
	return kept
}

func main() {
	for _, b := range run([]int{4, 4, 2}) {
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
