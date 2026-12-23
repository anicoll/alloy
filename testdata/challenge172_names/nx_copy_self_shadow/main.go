// nx_copy_self_shadow: the new buf shadows the outer one, so copy(buf, buf) copies the fresh zeros onto themselves.
package main

import "fmt"

func run() {
	buf := []byte("outer!")
	for i := range 3 {
		buf := make([]byte, len(buf))
		copy(buf, buf)
		fmt.Println(show(buf))
		fill(buf, byte('a'+i))
	}
	fmt.Println(show(buf))
}

func main() { run() }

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
