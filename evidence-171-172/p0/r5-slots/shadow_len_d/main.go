package main

import "fmt"

var X [2][]byte

func put(d []byte, i int) {
	{
		d := make([]byte, len(d))
		copy(d, d)
		X[i] = d
	}
}

func main() {
	put([]byte("aaaa"), 0)
	X[0][0] = 'z'
	put([]byte("bbbb"), 0)
	fmt.Printf("%q\n", string(X[0]))
}
