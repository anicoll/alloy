// nx_g_append_shadow_pkg: the package declares its own append, in another file, that skips one byte before each part.
package main

import "fmt"

func run(rows [][]byte) {
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row[:1]...)
		buf = append(buf, row...)
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
}

func main() { run([][]byte{[]byte("abcdefgh"), []byte("ijk"), []byte("l")}) }

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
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
