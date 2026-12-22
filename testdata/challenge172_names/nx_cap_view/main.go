// nx_cap_view: the capacity of a fresh buffer is its length, and appending past it must not write into it.
package main

import "fmt"

func run(sizes []int) {
	for i, n := range sizes {
		buf := make([]byte, n)
		fmt.Println(cap(buf), show(buf[:cap(buf)]))
		fill(buf, byte('a'+i))
		longer := append(buf, '!')
		longer[0] = '?'
		fmt.Println(show(buf), show(longer))
	}
}

func main() { run([]int{9, 4, 6}) }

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
