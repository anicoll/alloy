// nx_g_cap_view: bytes between length and capacity read as zero after a fresh append.
package main

import "fmt"

func run(rows []string) {
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		fmt.Println(show(buf), tally(buf[len(buf):cap(buf)]))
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
