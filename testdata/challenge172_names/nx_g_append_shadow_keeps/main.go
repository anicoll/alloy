// nx_g_append_shadow_keeps: append is a local function that also keeps the grown slice.
package main

import "fmt"

func run(rows []string) {
	var kept [][]byte
	real := func(b []byte, s string) []byte { return fmt.Append(b, s) }
	append := func(b []byte, s string) []byte {
		b = real(b, s)
		next := make([][]byte, len(kept)+1)
		copy(next, kept)
		next[len(kept)] = b
		kept = next
		return b
	}
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row)
		fmt.Println(show(buf))
	}
	for _, b := range kept {
		fmt.Println(show(b))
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
