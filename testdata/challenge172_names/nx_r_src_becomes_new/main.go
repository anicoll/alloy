// nx_r_src_becomes_new: src names the row when buf is sized and the second fresh buffer when it is copied.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
		buf := make([]byte, len(src))
		{
			src := make([]byte, len(src))
			copy(buf, src)
			fmt.Println(show(buf), show(src))
			fill(src, 'y')
		}
		fill(buf, 'x')
	}
}

func main() { run([]string{"abcd", "efgh", "ij"}) }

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
