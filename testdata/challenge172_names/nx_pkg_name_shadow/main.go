// nx_pkg_name_shadow: the package name cfg is shadowed by a local record with a shorter Data in the same statement.
package main

import (
	"fmt"

	"example.com/nx/nx_pkg_name_shadow/cfg"
)

type local struct{ Data string }

func run() {
	for i := range 3 {
		buf, cfg := make([]byte, len(cfg.Data)), local{Data: "ab"[:i%2+1]}
		copy(buf, cfg.Data)
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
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
