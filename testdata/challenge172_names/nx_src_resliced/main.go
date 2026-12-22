// nx_src_resliced: src is cut down between the allocation and the copy.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
		buf := make([]byte, len(src))
		src = src[:len(src)/2]
		copy(buf, src)
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
}

func main() { run([]string{"abcdef", "ghijkl", "mnop"}) }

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
