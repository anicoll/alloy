// nx_len_shadow_pkg: the package declares its own len, in another file, that rounds up to 8.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
		buf := make([]byte, len(src))
		copy(buf, src)
		fmt.Println(show(buf))
	}
}

func main() { run([]string{"longest8", "mid", "of"}) }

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
