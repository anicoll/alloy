// nx_min_shadow: min is a local function that adds, so the buffer is longer than the source.
package main

import "fmt"

func run(rows []string) {
	min := func(a, b int) int { return a + b }
	for _, src := range rows {
		buf := make([]byte, min(len(src), 2))
		copy(buf, src)
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
}

func main() { run([]string{"abcd", "efgh", "i"}) }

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
