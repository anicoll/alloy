package main

var X [2][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
//line main.go:10:1
	X[i] = d
}
