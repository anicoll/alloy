package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func consume(p []byte) {
	panic(p) // the slice escapes as a panic value (boxed)
}

func launch() {
	consume(build(4))
}

func main() {
	defer func() { _ = recover() }()
	launch()
	fmt.Println("unreached")
}
