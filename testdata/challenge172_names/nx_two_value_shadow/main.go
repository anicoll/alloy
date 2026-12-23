// nx_two_value_shadow: the same statement declares a shorter src, which is what copy reads.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
		buf, src := make([]byte, len(src)), src[:1]
		copy(buf, src)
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
