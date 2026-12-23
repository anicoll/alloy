// nx_copy_shadow_pkg: the package declares its own copy, in another file, that writes every second byte.
package main

import "fmt"

func run(rows [][]byte) {
	for _, src := range rows {
		buf := make([]byte, len(src))
		copy(buf, src)
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
}

func main() { run([][]byte{[]byte("abcdef"), []byte("ghijkl"), []byte("mno")}) }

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
