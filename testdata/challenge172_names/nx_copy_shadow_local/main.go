// nx_copy_shadow_local: copy is a local function that writes one byte only.
package main

import "fmt"

func run(rows [][]byte) {
	copy := func(dst, src []byte) int { dst[0] = src[0]; return 1 }
	for _, src := range rows {
		buf := make([]byte, len(src))
		copy(buf, src)
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
}

func main() { run([][]byte{[]byte("abcd"), []byte("efgh"), []byte("ij")}) }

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
