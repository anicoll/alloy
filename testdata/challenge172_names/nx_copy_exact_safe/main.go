// nx_copy_exact_safe: the inner src is declared before the buffer, so length and copy use the same string and cover it all.
package main

import "fmt"

func run(rows []string) {
	src := "outer row"
	for _, row := range rows {
		src := row[1:]
		buf := make([]byte, len(src))
		copy(buf, src)
		fmt.Println(len(buf), show(buf))
	}
	fmt.Println(src)
}

func main() { run([]string{"-abcd", "-efgh", "-ij"}) }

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
