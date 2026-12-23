// nx_copy_src_tail: the source starts at offset 2, so the last two bytes stay zero.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
		buf := make([]byte, len(src))
		copy(buf, src[2:])
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
}

func main() { run([]string{"abcdef", "ghijkl", "mno"}) }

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
