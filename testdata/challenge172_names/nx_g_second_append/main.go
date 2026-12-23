// nx_g_second_append: two slices appended from the same prefix share spare room; the first keeps its own bytes only if capacity is as fresh.
package main

import "fmt"

func run(rows []string) {
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row[:1]...)
		view := buf[:4]
		fmt.Println(show(view))
		buf = append(buf, row...)
		fmt.Println(show(buf))
	}
}

func main() { run([]string{"abcdef", "ghi", "jk"}) }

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
