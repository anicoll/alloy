// nx_copy_conditional: the copy runs for even rounds only.
package main

import "fmt"

func run(rows []string) {
	for i, src := range rows {
		buf := make([]byte, len(src))
		if i%2 == 0 {
			copy(buf, src)
		}
		fmt.Println(show(buf))
	}
}

func main() { run([]string{"abcd", "efgh", "ijkl", "mno"}) }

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
