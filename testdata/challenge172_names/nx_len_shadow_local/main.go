// nx_len_shadow_local: len is a local function that always says 8, so the copy covers only a prefix.
package main

import "fmt"

func run(rows []string) {
	len := func(string) int { return 8 }
	for _, src := range rows {
		buf := make([]byte, len(src))
		copy(buf, src)
		fmt.Println(show(buf))
	}
}

func main() { run([]string{"longest8", "mid", "of"}) }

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
