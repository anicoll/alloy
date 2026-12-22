package main

import "fmt"

var g [4][]byte

func gput(i int, v []byte) { d := make([]byte, len(v)); copy(d, v); g[i] = d }

type dst interface{ lend([]byte) }
type t[T any] struct{}

func (t[T]) lend(b []byte) { g[0] = b }
func main() {
	b := []byte("aaaa")
	var s dst = t[int]{}
	s.lend(b)
	gput(0, []byte("bbbb"))
	fmt.Println(string(b))
}
