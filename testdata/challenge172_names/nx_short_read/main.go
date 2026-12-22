// nx_short_read: readFull returns early at the end of the input and the whole buffer is shown.
package main

import "fmt"

type source struct{ data string }

func (s *source) read(p []byte) int {
	n := copy(p, s.data)
	if n > 3 {
		n = 3
	}
	s.data = s.data[n:]
	return n
}

func readFull(s *source, p []byte) int {
	n := 0
	for n < len(p) {
		m := s.read(p[n:])
		if m == 0 {
			return n
		}
		n += m
	}
	return n
}

func run(s *source) {
	for range 3 {
		buf := make([]byte, 8)
		n := readFull(s, buf)
		fmt.Println(n, show(buf))
	}
}

func main() { run(&source{data: "abcdefghijk"}) }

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
