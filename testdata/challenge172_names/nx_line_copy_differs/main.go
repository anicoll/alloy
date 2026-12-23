// nx_line_copy_differs: two loops claim one position; the first is fully overwritten by its copy, the second only in part.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
//line t.go:20:1
		buf := make([]byte, len(src))
		copy(buf, src)
		fmt.Println(show(buf))
	}
	for _, src := range rows {
//line t.go:20:1
		buf := make([]byte, len(src))
		copy(buf, src[1:])
		fmt.Println(show(buf))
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
