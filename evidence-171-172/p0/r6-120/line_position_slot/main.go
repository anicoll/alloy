package main

import "fmt"

var X [2][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
//line shared.go:10:1
	X[i] = d
//line main.go:101:1
}

func fill(X *[2][]byte, i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
//line shared.go:10:1
	X[i] = d
//line main.go:201:1
}

func main() {
	put(0, []byte("aaa"))
	var x [2][]byte
	fill(&x, 0, []byte("aaa"))
	old := x[0]
	fill(&x, 0, []byte("bbb"))
	fmt.Println(string(old), string(x[0]))
}
