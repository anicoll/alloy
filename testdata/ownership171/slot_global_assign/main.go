package main

import "fmt"

var slots [4][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	slots[i] = d
}

func main() {
	b := []byte("aaaa")
	x := [4][]byte{b}
	slots = x
	put(0, []byte("bbbb"))
	fmt.Println(string(b))
}
