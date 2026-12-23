// nx_shadowed_keep_retain: only the outer kept receives the buffer; the inner name kept hides that in the same block.
package main

import "fmt"

func run(sizes []int) {
	kept := []byte("none")
	for i, n := range sizes {
		buf := make([]byte, n)
		fill(buf, byte('a'+i))
		if i == 1 {
			kept = buf
		}
		{
			kept := buf[:1]
			fmt.Println(show(kept))
		}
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
