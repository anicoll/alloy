// nx_g_holder_self: a callee stores the slice in a holder that the holder itself points to from outside the loop.
package main

import "fmt"

type holder struct {
	last []byte
	top  *holder
}

func put(h *holder, b []byte) { h.top.last = b }

func run(rows []string) {
	top := &holder{}
	top.top = top
	for i, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		if i == 0 {
			put(&holder{top: top}, buf)
		}
		fmt.Println(show(buf))
	}
	fmt.Println(show(top.last))
}

func main() { run([]string{"abcdefgh", "ijk", "l"}) }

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
