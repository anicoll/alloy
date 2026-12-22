// nx_copy_looped: a loop copies one byte in every three.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
		buf := make([]byte, len(src))
		for j := 0; j < len(src); j += 3 {
			copy(buf[j:j+1], src[j:])
		}
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
}

func main() { run([]string{"abcdef", "ghijkl", "mnop"}) }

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
