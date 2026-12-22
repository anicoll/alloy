package main

import "fmt"

var g [4][]byte

func gput(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	g[i] = d
}

func main() { gput(0, []byte("aaaa")); gput(0, []byte("bbbb")); fmt.Println(string(g[0])) }
