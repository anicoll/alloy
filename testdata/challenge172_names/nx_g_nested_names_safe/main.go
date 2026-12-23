// nx_g_nested_names_safe: an outer and an inner loop each declare a buf; neither outlives its iteration.
package main

import "fmt"

func run(rows [][]string) {
	for _, row := range rows {
		var buf []byte
		for _, w := range row {
			var buf []byte
			buf = append(buf, w...)
			buf = append(buf, '/')
			fmt.Println(len(buf), show(buf))
		}
		buf = append(buf, row[0]...)
		fmt.Println(len(buf), show(buf))
	}
}

func main() { run([][]string{{"abc", "d"}, {"ef"}, {"g", "hi"}}) }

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
