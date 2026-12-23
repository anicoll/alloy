// nx_carried_copy_retain: src is the previous buffer during the copy, and the first buffer is read at the end.
package main

import "fmt"

func run(src []byte) {
	var first []byte
	for i := range 4 {
		buf := make([]byte, len(src))
		copy(buf, src)
		buf[i] = byte('A' + i)
		if i == 0 {
			first = buf
		}
		src = buf
		fmt.Println(show(src))
	}
	fmt.Println(show(first))
}

func main() { run([]byte("abcd")) }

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
