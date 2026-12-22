// nx_r_holder_child: a callee stores one buffer in the parent of the holder it is given.
package main

import "fmt"

type holder struct {
	b      []byte
	parent *holder
}

func put(h *holder, b []byte) {
	h.b = b
	if h.parent.b == nil {
		h.parent.b = h.b
	}
}

func run(sizes []int) {
	top := &holder{}
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, byte('a'+i))
		copy(b, a)
		put(&holder{parent: top}, b)
	}
	fmt.Println(show(top.b))
}

func main() { run([]int{4, 4, 2}) }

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
