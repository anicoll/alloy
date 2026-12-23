// nx_part_helper_generic: a generic helper fills the first half only.
package main

import "fmt"

func half[S ~[]E, E any](s S, v E) {
	for i := range len(s) / 2 {
		s[i] = v
	}
}

func run(sizes []int) {
	for i, n := range sizes {
		buf := make([]byte, n)
		half(buf, byte('a'+i))
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
}

func main() { run([]int{6, 6, 4}) }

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
