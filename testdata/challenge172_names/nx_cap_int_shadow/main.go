// nx_cap_int_shadow: cap and int are ordinary local names here.
package main

import "fmt"

func run(sizes []uint) {
	int, cap := "int", func([]byte) uint { return 1000 }
	for _, n := range sizes {
		buf := make([]byte, n)
		fmt.Println(int, cap(buf), show(buf))
		fill(buf, 'x')
	}
}

func main() { run([]uint{4, 4, 2}) }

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
