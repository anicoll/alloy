// nx_g_nil_first: a fresh var buf is nil when nothing is appended; a helper reports it.
package main

import "fmt"

func isNil[S ~[]E, E any](s S) bool { return s == nil }

func run(rows []string) {
	for _, row := range rows {
		var buf []byte
		if len(row) > 1 {
			buf = append(buf, row...)
		}
		fmt.Println(isNil(buf), show(buf))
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
