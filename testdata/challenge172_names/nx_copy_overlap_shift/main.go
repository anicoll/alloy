// nx_copy_overlap_shift: an overlapping copy moves the buffer onto itself; the front was never written.
package main

import "fmt"

func run(rows []string) {
	for _, src := range rows {
		buf := make([]byte, len(src)+2)
		buf[2] = src[0]
		copy(buf, buf[1:])
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
}

func main() { run([]string{"abcd", "efgh", "ij"}) }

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
