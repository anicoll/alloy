package main

import "fmt"

type closer interface{ Close() }
type cl[T any] struct{ out *[]byte }

func (x cl[T]) Close() { *x.out = g[0] }

var g [4][]byte

func gput(i int, v []byte) { d := make([]byte, len(v)); copy(d, v); g[i] = d }
func main() {
	var o []byte
	gput(0, []byte("aaaa"))
	var c closer = cl[int]{&o}
	c.Close()
	gput(0, []byte("bbbb"))
	fmt.Println(string(o))
}
