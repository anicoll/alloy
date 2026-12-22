// nx_shadowed_keep_safe: only the inner kept receives the buffer, and it ends with the iteration.
package main

import "fmt"

func run(sizes []int) {
	kept := []byte("none")
	for i, n := range sizes {
		buf := make([]byte, n)
		{
			kept := buf
			fmt.Println(show(kept))
			fill(kept, byte('a'+i))
		}
		fmt.Println(show(buf))
	}
	fmt.Println(show(kept))
}

func main() { run([]int{4, 4, 4}) }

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
