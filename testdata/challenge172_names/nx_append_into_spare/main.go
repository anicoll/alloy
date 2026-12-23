// nx_append_into_spare: appending to buf[:0] writes the front of the same buffer, and the rest must read as zero.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
		buf := make([]byte, 8)
		used := append(buf[:0], src...)
		fmt.Println(len(used), show(buf))
	}
}

func main() { run([]string{"abcdefg", "hij", "k"}) }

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
