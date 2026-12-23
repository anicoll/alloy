// nx_clear_shadow: clear is a local function that does nothing, so inserted clearing that uses the name would not clear.
package main

import "fmt"

func run(sizes []int) {
	cleared := 0
	clear := func(b []byte) { cleared += len(b) }
	for i, n := range sizes {
		buf := make([]byte, n)
		fmt.Println(show(buf))
		fill(buf, byte('a'+i))
		clear(buf)
		fmt.Println(show(buf), cleared)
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
