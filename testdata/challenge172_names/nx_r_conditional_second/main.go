// nx_r_conditional_second: the second buffer exists in some rounds only, so its place in shared storage changes.
package main

import "fmt"

func run(sizes []int) {
	for i, n := range sizes {
		a := make([]byte, n)
		if i%2 == 0 {
			b := make([]byte, n+1)
			fmt.Println(show(b))
			fill(b, 'b')
		}
		c := make([]byte, n)
		fmt.Println(show(a), show(c))
		fill(a, 'a')
		fill(c, 'c')
	}
}

func main() { run([]int{4, 4, 3, 5}) }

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
