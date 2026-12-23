package main

import "fmt"

var g [4][]byte

func gput(i int, v []byte) { d := make([]byte, len(v)); copy(d, v); g[i] = d }

type src interface{ get() []byte }
type t[T any] struct{}

func (t[T]) get() []byte { return g[0] }

type u struct{ t[int] }

func main() {
	var s src = u{}
	gput(0, []byte("aaaa"))
	old := s.get()
	gput(0, []byte("bbbb"))
	fmt.Println(string(old))
}
