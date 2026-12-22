// nx_r_copy_shadow_pkg: the package declares its own copy, in another file, that writes from the back.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
		a := make([]byte, len(src))
		copy(a, src)
		b := make([]byte, len(src))
		copy(b, src)
		b[0] = '-'
		fmt.Println(show(a), show(b))
		fill(a, 'x')
	}
}

func main() { run([]string{"abcdef", "ghijkl", "mno"}) }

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
