// nx_g_line_two_funcs: two functions claim one position; the second keeps its slices.
package main

import "fmt"

func total(rows []string) (t int) {
	for _, row := range rows {
//line grow.y:8:1
		var buf []byte
		buf = append(buf, row...)
		t += tally(buf)
	}
	return t
}

func keepAll(rows []string) (out [][]byte) {
	for _, row := range rows {
//line grow.y:8:1
		var buf []byte
		buf = append(buf, row...)
		out = append(out, buf)
	}
	return out
}

func main() {
	rows := []string{"abcdefgh", "ijk", "l"}
	fmt.Println(total(rows))
	for _, b := range keepAll(rows) {
		fmt.Println(show(b))
	}
}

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
