// nx_g_append_shadow_local: append is a local function that extends the length without writing the bytes.
package main

import "fmt"

func run(rows [][]byte) {
	append := func(b []byte, more ...byte) []byte {
		if n := len(b) + len(more); n <= cap(b) {
			return b[:n]
		}
		return make([]byte, 16)[:len(b)+len(more)]
	}
	for i, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		fmt.Println(show(buf))
		fill(buf, byte('p'+i))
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
