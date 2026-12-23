// nx_build_tag_keep: with build tag nxkeep note stores every buffer.
// Analysed and run with build tag nxkeep.
package main

import "fmt"

func run(sizes []int) {
	for i, n := range sizes {
		buf := make([]byte, n)
		fmt.Println(show(buf))
		fill(buf, byte('a'+i))
		note(buf)
	}
	report()
}

func main() { run([]int{4, 4, 3}) }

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
