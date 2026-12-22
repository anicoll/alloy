package main

import "fmt"

var X [2][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
//line gen.go:100:1
	X[i] = d
}

func fill(X *[2][]byte, i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
//line gen.go:100:1
	X[i] = d
}

func main() {
	put(0, []byte("aaaa"))
	var r [2][]byte
	fill(&r, 0, []byte("aaaa"))
	k := r[0]
	fill(&r, 0, []byte("bbbb"))
	fmt.Println(string(k), string(X[0]))
}
