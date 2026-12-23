// nx_g_siblings_safe: two loops in sequence use the same name.
package main

import "fmt"

func run(rows []string) {
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		fmt.Println(len(buf), show(buf))
	}
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row[:1]...)
		fmt.Println(len(buf), show(buf))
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
