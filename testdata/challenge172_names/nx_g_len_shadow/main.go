// nx_g_len_shadow: len is a local function that says 5, so the reslice reaches past the real length.
package main

import "fmt"

func run(rows []string) {
	len := func([]byte) int { return 5 }
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		fmt.Println(show(buf[0:len(buf)]))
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
