// nx_range_stops: the range fill breaks at the first space.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
		buf := make([]byte, len(src))
		for i := range src {
			if src[i] == ' ' {
				break
			}
			buf[i] = src[i]
		}
		fmt.Println(show(buf))
	}
}

func main() { run([]string{"abcdefg", "hi there", "j klm"}) }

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
