// nx_r_len_shadow: len is a local function that always says 7.
package main

import "fmt"

func run(rows []string) {
	len := func(string) int { return 7 }
	for _, src := range rows {
		a := make([]byte, len(src))
		copy(a, src)
		b := make([]byte, len(src))
		copy(b, src[1:])
		fmt.Println(show(a), show(b))
	}
}

func main() { run([]string{"abcdefg", "hij", "kl"}) }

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
