// nx_const_shadowed_by_var: the constant n sizes the buffer; a later variable n bounds the fill.
package main

import "fmt"

const n = 6

func run() {
	for i := range 3 {
		buf := make([]byte, n)
		n := 3 - i
		for j := range n {
			buf[j] = byte('a' + i)
		}
		fmt.Println(n, show(buf))
	}
	fmt.Println(n)
}

func main() { run() }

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
