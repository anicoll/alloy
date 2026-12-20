package main

import "fmt"

var keep [][]byte

func mk(n int) []byte { return make([]byte, n) }

func main() {
	for i := 0; i < 3; i++ {
		b := mk(4)
		b[0] = byte('a' + i)
		keep = append(keep, b)
	}
	for i := 0; i < 3; i++ {
		b := mk(4)
		b[0] = byte('x' + i)
		_ = b
	}
	fmt.Printf("%q\n", keep)
}
