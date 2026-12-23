// nx_copy_offsets: the copy starts at offset 2 of the buffer, so bytes 0 and 1 stay zero.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
		buf := make([]byte, len(src))
		copy(buf[2:], src)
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
