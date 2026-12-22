package main

import "fmt"

type S struct{ buf []byte }

func get(s *S) []byte { return s.buf }

func main() {
	b := make([]byte, 4)
	s := &S{buf: b}
	m := map[int][]byte{0: b}
	list := [][]byte{b}
	ch := make(chan []byte, 1)
	ch <- b
	var x any = b
	b = nil
	_, _, _, _, _ = s, m, list, ch, x
	for _, b := range list {
		fmt.Println(b[0])
	}
	fmt.Println(b == nil)
}
