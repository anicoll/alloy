// nx_g_cap_view_helper: as g_cap_view, but a generic helper looks past the length.
package main

import "fmt"

func spare[S ~[]E, E any](s S) S { return s[len(s):cap(s)] }

func run(rows []string) {
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		fmt.Println(show(buf), tally(spare(buf)))
	}
}

func main() { run([]string{"abcdefgh", "ijk", "l"}) }

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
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
