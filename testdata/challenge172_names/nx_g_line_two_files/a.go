// nx_g_line_two_files: two files claim one position; the loop in b.go shows bytes past the length.
package main

import "fmt"

func plain(rows []string) {
	for _, row := range rows {
//line grow.y:9:1
		var buf []byte
		buf = append(buf, row...)
		fmt.Println(show(buf))
	}
}

func main() {
	plain([]string{"abcdefgh", "ijk", "l"})
	past([]string{"abcdefgh", "ijk", "l"})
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
