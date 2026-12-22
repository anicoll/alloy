// nx_recv_field_shadow: the receiver s is shadowed in the same statement by a node whose data is shorter.
package main

import "fmt"

type node struct {
	data []byte
	next *node
}

func (s *node) walk() {
	for range 3 {
		buf, s := make([]byte, len(s.data)), s.next
		copy(buf, s.data)
		fmt.Println(show(buf))
		fill(buf, 'x')
	}
}

func main() {
	n := &node{data: []byte("abcdef"), next: &node{data: []byte("gh")}}
	n.walk()
}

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
