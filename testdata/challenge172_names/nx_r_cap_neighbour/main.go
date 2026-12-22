// nx_r_cap_neighbour: the capacity of the first buffer must not reach into the second.
package main

import "fmt"

func run(sizes []int) {
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(b, byte('a'+i))
		fmt.Println(cap(a), show(a[:cap(a)][:n]))
		grown := append(a, '!')
		fmt.Println(show(grown), show(b))
	}
}

func main() { run([]int{4, 4, 2}) }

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
