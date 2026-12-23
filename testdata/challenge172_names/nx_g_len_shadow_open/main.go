// nx_g_len_shadow_open: len is a local variable, a plain number larger than the length.
package main

import "fmt"

func run(rows []string) {
	for i, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		len := 6 - i
		fmt.Println(show(buf[:len]))
	}
}

func main() { run([]string{"abcdefgh", "ijk", "l"}) }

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
