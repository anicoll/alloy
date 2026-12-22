// nx_dot_import_shadow: Src is dot-imported and the new buffer shadows it, so the copy is from the fresh buffer.
package main

import (
	"fmt"

	. "example.com/nx/nx_dot_import_shadow/data"
)

func run() {
	for i := range 3 {
		Src := make([]byte, len(Src))
		copy(Src, Src)
		fmt.Println(show(Src))
		fill(Src, byte('a'+i))
	}
	fmt.Println(show(Src))
}

func main() { run() }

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
