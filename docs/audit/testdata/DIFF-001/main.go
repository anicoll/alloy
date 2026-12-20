package main

import "fmt"

func read(p []byte) byte { return p[0] }

func main() {
	b := make([]byte, 8)
	x := b[0]
	y := read(b)
	fmt.Println(x, y)
}
