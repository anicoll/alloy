// nx_r_copy_self_shadow: the second buffer shadows its own source, so the copy is from fresh zeros.
package main

import "fmt"

func run() {
	b := []byte("outer")
	for i := range 3 {
		a := make([]byte, 4)
		b := make([]byte, len(b))
		copy(b, b)
		fmt.Println(show(a), show(b))
		fill(a, byte('a'+i))
		fill(b, byte('p'+i))
	}
	fmt.Println(show(b))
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
